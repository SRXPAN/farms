// No public destination parameter, client identifiers, raw partner references or private network access.
const utf8 = new TextEncoder()
const hex = data => Array.from(new Uint8Array(data), b => b.toString(16).padStart(2, '0')).join('')
const sha = async value => hex(await crypto.subtle.digest('SHA-256', utf8.encode(value)))
const headers = {'Cache-Control':'no-store', 'Referrer-Policy':'no-referrer', 'X-Robots-Tag':'noindex'}
const empty = status => new Response(null, {status, headers})
const ok = value => Response.json(value, {headers})
const route = /^\/r\/([a-z0-9_-]{1,64})\/(youtube|tiktok|instagram|facebook|threads|x)\/([a-f0-9]{32})\.([a-f0-9]{32})$/
const id = /^[a-f0-9]{32}$/

function same(a, b) {
  if (a.length !== b.length) return false
  let diff = 0
  for (let i=0; i<a.length; ++i) diff |= a.charCodeAt(i) ^ b.charCodeAt(i)
  return diff === 0
}
async function authorized(request, token) {
  const value = request.headers.get('authorization') || ''
  return same(await sha(value), await sha('Bearer ' + token))
}

async function redirect(request, env, match) {
  const [, brand, platform, slug, signature] = match
  const offers = JSON.parse(env.OFFERS)
  if (!Object.hasOwn(offers, brand) || typeof offers[brand] !== 'string') return empty(404)
  const raw = offers[brand]
  const to = new URL(raw)
  if (to.protocol !== 'https:' || to.username || to.password || to.host === new URL(request.url).host) return empty(403)
  const key = await crypto.subtle.importKey('raw', utf8.encode(env.TRACKER_SIGNING_SECRET),
    {name:'HMAC', hash:'SHA-256'}, false, ['sign'])
  const expected = hex(await crypto.subtle.sign('HMAC', key, utf8.encode(brand+'/'+platform+'/'+slug+'\n'+raw)))
  if (!same(expected.slice(0,32), signature)) return empty(404)
  if (/prefetch|preview/i.test(request.headers.get('sec-purpose') || request.headers.get('purpose') || '')) return empty(204)
  const click = crypto.randomUUID().replaceAll('-','')
  for (const [k,v] of Object.entries({utm_source:platform, utm_campaign:brand, utm_content:slug, subid:click})) to.searchParams.set(k,v)
  await env.DB.prepare("INSERT INTO events(slug,kind,click_id,tx_id,amount_cents,occurred_at) VALUES(?,'click',?,?,0,?)")
    .bind(slug,click,click,new Date().toISOString()).run()
  return new Response(null, {status:302, headers:{...headers, Location:to.href}})
}

async function postback(request, env) {
  if (!await authorized(request, env.TRACKER_POSTBACK_TOKEN)) return empty(401)
  if (!/^application\/json(?:;|$)/i.test(request.headers.get('content-type')||'')) return empty(415)
  if (Number(request.headers.get('content-length'))>4096) return empty(413)
  let data
  try {
    const reader = request.body.getReader()
    let text = ''
    const decoder = new TextDecoder('utf-8', {fatal:true})
    for (;;) {
      const {done, value} = await reader.read()
      if (done) break
      text += decoder.decode(value,{stream:true})
      if (text.length>4096) { await reader.cancel(); return empty(413) }
    }
    data = JSON.parse(text + decoder.decode())
  } catch { return empty(400) }
  const {kind, click_id:click, transaction_id:rawRef, event_id:eventId, amount_cents:amount, currency, status:rawStatus} = data || {}
  const reference = rawRef || eventId
  if (!['conversion','refund'].includes(kind) || currency!=='USD' || typeof click!=='string' || !id.test(click) ||
      !Number.isSafeInteger(amount) || amount<=0 || amount>100000000 || typeof reference!=='string' ||
      !/^[A-Za-z0-9_.:-]{1,120}$/.test(reference)) return empty(400)
  let status
  if (kind==='refund') {
    if (rawStatus!==undefined && rawStatus!=='refund') return empty(400)
    status = 'refund'
  } else {
    status = rawStatus===undefined ? 'approved' : rawStatus
    if (typeof status!=='string' || !['pending','approved','paid'].includes(status)) return empty(400)
  }
  const tx = await sha(reference)
  // A promotion takes the INSERT's fresh AUTOINCREMENT sequence. A puller that
  // has already seen pending/approved will see the new version exactly once.
  const source = kind==='refund'
    ? "kind='conversion' AND tx_id=? AND amount_cents=? AND status IN ('approved','paid')"
    : "kind='click'"
  const extra = kind==='refund' ? [tx,amount] : []
  await env.DB.prepare(`INSERT INTO events(slug,kind,click_id,tx_id,amount_cents,status,occurred_at)
    SELECT slug,?,click_id,?,?,?,? FROM events WHERE click_id=? AND ${source}
    ON CONFLICT(kind,tx_id) DO UPDATE SET
      seq=excluded.seq, status=excluded.status,
      occurred_at=CASE WHEN events.status='pending' THEN excluded.occurred_at ELSE events.occurred_at END
    WHERE events.kind='conversion' AND events.click_id=excluded.click_id
      AND events.amount_cents=excluded.amount_cents AND events.slug=excluded.slug
      AND ((events.status='pending' AND excluded.status IN ('approved','paid'))
        OR (events.status='approved' AND excluded.status='paid'))
      AND NOT EXISTS (SELECT 1 FROM events r WHERE r.kind='refund' AND r.tx_id=excluded.tx_id)`)
    .bind(kind,tx,amount,status,new Date().toISOString(),click,...extra).run()
  const row = await env.DB.prepare('SELECT amount_cents,click_id,status FROM events WHERE kind=? AND tx_id=?').bind(kind,tx).first()
  if (!row || row.amount_cents!==amount || row.click_id!==click || row.status!==status) return empty(409)
  return ok({accepted:true})
}

export default {
  async fetch(request, env) {
    try {
      const secrets = [env.TRACKER_SIGNING_SECRET,env.TRACKER_POSTBACK_TOKEN,env.TRACKER_PULL_TOKEN]
      if (!secrets.every(s => typeof s==='string' && /^[!-~]{32,256}$/.test(s)) || new Set(secrets).size!==3) return empty(503)
      const u = new URL(request.url)
      if (u.protocol!=='https:') return empty(403)
      if (request.method==='GET' && u.pathname==='/events') {
        if (!await authorized(request,env.TRACKER_PULL_TOKEN)) return empty(401)
        const after = u.searchParams.get('after')
        if (!after || !/^\d+$/.test(after) || !Number.isSafeInteger(Number(after))) return empty(400)
        const {results} = await env.DB.prepare('SELECT * FROM events WHERE seq>? ORDER BY seq LIMIT 101').bind(Number(after)).all()
        return ok({events:results.slice(0,100),more:results.length>100})
      }
      if (request.method==='POST' && u.pathname==='/postback') return await postback(request,env)
      const match = route.exec(u.pathname)
      if (request.method==='GET' && match) return await redirect(request,env,match)
      return empty(404)
    } catch { return empty(503) }
  }
}
