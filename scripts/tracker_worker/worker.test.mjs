import test from 'node:test'
import assert from 'node:assert/strict'
import {DatabaseSync} from 'node:sqlite'
import {readFileSync} from 'node:fs'
import {createHmac} from 'node:crypto'
import worker from './worker.mjs'

const secret = 's'.repeat(32), pull = 'p'.repeat(32), partner = 'a'.repeat(32)
const offer = 'https://store.example/buy?a=1'
const slug = 'a'.repeat(32)
const path = 'brand/youtube/'+slug
const signature = createHmac('sha256',secret).update(path+'\n'+offer).digest('hex').slice(0,32)
const url = '/r/'+path+'.'+signature

function fixture() {
  const db = new DatabaseSync(':memory:')
  db.exec(readFileSync(new URL('./schema.sql',import.meta.url),'utf8'))
  const DB = {prepare(sql) {
    const s = db.prepare(sql)
    return {bind(...args) {
      return {first:()=>s.get(...args),run:()=>s.run(...args),all:()=>({results:s.all(...args)})}
    }}
  }}
  const env = {DB,OFFERS:JSON.stringify({brand:offer}),TRACKER_SIGNING_SECRET:secret,
    TRACKER_POSTBACK_TOKEN:partner,TRACKER_PULL_TOKEN:pull}
  return (path, token, body, extra={})=>worker.fetch(new Request('https://tracker.example'+path, {
    method:body?'POST':'GET',body:JSON.stringify(body),
    headers:{authorization:'Bearer '+token,'content-type':'application/json',...extra}
  }),env)
}

test('deal binding, replay, rejection, full reversal and cursor', async ()=>{
  const send = fixture()
  assert.equal((await send(url.replace('youtube','instagram'))).status,404)
  assert.equal((await send(url,null,undefined,{'Sec-Purpose':'prefetch'})).status,204)
  const r = await send(url+'?url=https://evil.example/')
  assert.equal(r.status,302)
  const to = new URL(r.headers.get('Location'))
  assert.equal(to.host,'store.example')
  assert.equal(to.searchParams.get('utm_content'),slug)
  const body = {kind:'conversion',click_id:to.searchParams.get('subid'),transaction_id:'order-1',currency:'USD',amount_cents:900}
  const post = (v,token=partner)=>send('/postback',token,{...body,...v})
  assert.equal((await post({},pull)).status,401)
  assert.equal((await post({currency:'EUR'})).status,400)
  assert.equal((await post({kind:'refund'})).status,409)
  for(const kind of ['conversion','refund']){
    for(let i=0;i<2;++i)assert.equal((await post({kind})).status,200)
    assert.equal((await post({kind,amount_cents:901})).status,409)
  }
  assert.equal((await send('/events?after=0',partner)).status,401)
  const page = await (await send('/events?after=0',pull)).json()
  assert.deepEqual(page.events.map(e=>e.kind),['click','conversion','refund'])
  assert.equal(JSON.stringify(page).includes(body.transaction_id),false)
  assert.equal((await (await send('/events?after='+page.events.at(-1).seq,pull)).json()).events.length,0)
})

test('batches are bounded without skipped events', async ()=>{
  const send = fixture()
  for(let i=0;i<103;i++)assert.equal((await send(url)).status,302)
  const a = await (await send('/events?after=0',pull)).json()
  assert.equal(a.more,true)
  const b = await (await send('/events?after='+a.events.at(-1).seq,pull)).json()
  assert.equal(b.events.length,3)
  assert.equal(b.more,false)
})

test('event_id alias and postback status validation and persistence', async ()=>{
  const send = fixture()
  const r = await send(url)
  assert.equal(r.status,302)
  const clickId = new URL(r.headers.get('Location')).searchParams.get('subid')
  const post = body => send('/postback',partner,{click_id:clickId,currency:'USD',amount_cents:1200,...body})

  // Reject mismatched or unknown status values.
  assert.equal((await post({kind:'conversion',event_id:'evt-bad-1',status:'refund'})).status,400)
  assert.equal((await post({kind:'conversion',event_id:'evt-bad-2',status:'bogus'})).status,400)
  assert.equal((await post({kind:'conversion',event_id:'evt-bad-3',status:123})).status,400)

  // Support event_id alias + pending/approved/paid conversion statuses, plus default approved.
  assert.equal((await post({kind:'conversion',event_id:'evt-pending',status:'pending'})).status,200)
  assert.equal((await post({kind:'conversion',event_id:'evt-paid',status:'paid'})).status,200)
  assert.equal((await post({kind:'conversion',event_id:'evt-default'})).status,200)
  // Replays are idempotent and a paid event cannot be demoted.
  assert.equal((await post({kind:'conversion',event_id:'evt-pending',status:'pending'})).status,200)
  assert.equal((await post({kind:'conversion',event_id:'evt-paid',status:'approved'})).status,409)
  assert.equal((await post({kind:'refund',event_id:'evt-pending'})).status,409)

  // Refund enforces status='refund' when provided and defaults to 'refund'.
  assert.equal((await post({kind:'refund',event_id:'evt-paid',status:'approved'})).status,400)
  assert.equal((await post({kind:'refund',event_id:'evt-paid',status:'refund'})).status,200)
  assert.equal((await post({kind:'refund',event_id:'evt-default'})).status,200)

  const page = await (await send('/events?after=0',pull)).json()
  assert.deepEqual(page.events.map(e=>[e.kind,e.status]),[
    ['click','approved'],
    ['conversion','pending'],
    ['conversion','paid'],
    ['conversion','approved'],
    ['refund','refund'],
    ['refund','refund'],
  ])
  assert.equal(JSON.stringify(page).includes('evt-pending'),false)
})

test('promotions cross the sync cursor once, preserve recognition time and cannot resurrect refunds',async()=>{
  const send = fixture()
  const click = async()=>new URL((await send(url)).headers.get('Location')).searchParams.get('subid')
  const click_id = await click(), other = await click()
  const write = (status,patch={})=>send('/postback',partner,{
    kind:status==='refund'?'refund':'conversion',click_id,transaction_id:'deal',amount_cents:437,currency:'USD',status,...patch})
  let after = 0
  async function readPage(){
    const {events} = await (await send('/events?after='+after,pull)).json()
    for (const e of events) {assert.ok(e.seq>after); after=e.seq}
    return events
  }
  assert.equal((await write('pending')).status,200)
  assert.deepEqual((await readPage()).map(e=>e.status),['approved','approved','pending'])
  assert.equal((await write('approved',{click_id:other})).status,409)
  assert.equal((await write('approved',{amount_cents:438})).status,409)
  assert.deepEqual(await readPage(),[])
  const responses=await Promise.all([write('approved'),write('approved')])
  assert.deepEqual(responses.map(r=>r.status),[200,200])
  const first=await readPage()
  assert.deepEqual(first.map(e=>e.status),['approved'])
  assert.equal((await write('paid')).status,200)
  const paid=await readPage()
  assert.deepEqual(paid.map(e=>e.status),['paid'])
  assert.equal(first[0].occurred_at,paid[0].occurred_at)
  assert.equal((await write('pending')).status,409)
  assert.equal((await write('refund')).status,200)
  assert.deepEqual((await readPage()).map(e=>e.status),['refund'])
  assert.equal((await write('refund')).status,200)
  assert.deepEqual(await readPage(),[])
  after=0
  assert.deepEqual((await readPage()).map(e=>e.status),['approved','approved','paid','refund'])
  await write('approved',{transaction_id:'early-refund'})
  await write('refund',{transaction_id:'early-refund'})
  assert.equal((await write('paid',{transaction_id:'early-refund'})).status,409)
})
