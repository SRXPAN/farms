'use strict';
(function () {
  const { el, api } = FW;
  let selectedId = null;
  let variants = [];
  let previewSeq = 0;
  let previewURL = '';
  let previewVersion = '';
  let loadSeq = 0;

  function clearPreview(message) {
    previewSeq++;
    previewVersion = '';
    if (previewURL) URL.revokeObjectURL(previewURL);
    previewURL = '';
    FW.mount('preview', el('p', { class: 'muted', text: message }));
  }

  // parseASS extracts Dialogue cues (seconds) from the burned-in .ass, stripping karaoke tags.
  function parseASS(text) {
    const toSec = (t) => { const [h, m, s] = t.split(':'); return (+h) * 3600 + (+m) * 60 + parseFloat(s); };
    return text.split(/\r?\n/).filter((l) => l.startsWith('Dialogue:')).map((line) => {
      const parts = line.slice(9).split(',');
      const textPart = parts.slice(9).join(',').replace(/\{[^}]*\}/g, '').trim();
      return { start: toSec(parts[1].trim()), end: toSec(parts[2].trim()), style: parts[3].trim(), text: textPart };
    }).sort((a, b) => a.start - b.start);
  }

  function script(v) {
    try { return JSON.parse(v.script_json || '{}'); } catch (_) { return {}; }
  }

  async function renderCues(v, video) {
    const host = el('ul', { class: 'cues' });
    try {
      const res = await fetch('/media/variant/' + v.id + '/subs');
      if (!res.ok) throw new Error('subs.ass недоступний');
      const cues = parseASS(await res.text());
      const items = cues.map((c) => el('li', {
        onclick: () => { video.currentTime = c.start + 0.01; video.play(); },
      }, el('span', { class: 'mono', text: c.start.toFixed(2) + '–' + c.end.toFixed(2) }),
      el('span', { class: c.style === 'Hook' ? 'hook' : '', text: (c.style === 'Hook' ? 'ХУК: ' : '') + c.text })));
      host.replaceChildren(...items);
      video.addEventListener('timeupdate', () => {
        const t = video.currentTime;
        cues.forEach((c, i) => items[i].classList.toggle('now', c.style !== 'Hook' && t >= c.start && t < c.end));
      });
    } catch (e) { host.replaceChildren(el('li', { class: 'muted', text: e.message })); }
    return host;
  }

  // Read a single local short in full. A player holding a Range request can lock
  // the previous MP4 during a Windows rerender or reuse bytes from that version.
  async function renderPreview(v) {
    const version = JSON.stringify([v.id, v.updated_at, v.status, v.publication_id, v.publication_status, v.post_url, v.script_json]);
    if (previewVersion === version) return;
    clearPreview('Завантаження прев’ю…');
    previewVersion = version;
    const seq = previewSeq;
    try {
      const response = await fetch('/media/variant/' + v.id + '/video');
      if (!response.ok) throw new Error('Відео недоступне');
      const data = await response.blob();
      if (seq !== previewSeq) return;
      previewURL = URL.createObjectURL(data);
      await display(v, seq);
    } catch (e) {
      if (seq === previewSeq) clearPreview(e.message);
    }
  }

  async function display(v, seq) {
    const panel = document.getElementById('preview');
    const sc = script(v);
    const video = el('video', {
      controls: true, preload: 'auto', src: previewURL,
      poster: v.cover_path ? '/media/variant/' + v.id + '/cover' : null,
    });
    const actions = el('div', { class: 'row wrap' }, FW.editButton(v));
    if (v.status === 'REVIEW_BUFFER') {
      actions.append(el('button', {
        class: 'btn primary', text: 'Approve',
        onclick: (e) => FW.busy(e.target, async () => { if (!await FW.approve(v)) return; FW.toast('Схвалено → READY. Натисніть «Export to Outbox».', 'ok'); show(); }),
      }));
    }
    const pubBlock = el('div', {});
    if (v.publication_id) {
      pubBlock.append(el('h2', { text: 'Публікація' }),
        el('p', {}, FW.badge(v.publication_status), ' ', el('span', { class: 'mono', text: v.publication_id }),
          ' · рекомендовано: ', FW.fmtTime(v.scheduled_at)));
      if (v.publication_status === 'EXPORTED' || v.publication_status === 'PUBLISHED') {
        pubBlock.append(el('button', {
          class: 'btn small', text: 'Відкрити папку пакета',
          onclick: (e) => FW.busy(e.target, async () => { const r = await api('POST', '/api/publications/' + v.publication_id + '/open-folder'); FW.toast(r.dir); }),
        }));
      }
      if (v.publication_status === 'EXPORTED') {
        const url = el('input', { type: 'url', placeholder: 'https://youtube.com/shorts/…', required: true });
        const form = el('form', { class: 'row wrap' }, url, el('button', { class: 'btn primary', type: 'submit', text: 'Publish Confirm' }));
        form.addEventListener('submit', (e) => {
          e.preventDefault();
          FW.busy(form.querySelector('button'), async () => {
            if (!await FW.confirmPost(v.publication_id, url.value)) return;
            FW.toast('Підтверджено → PUBLISHED', 'ok');
            show();
          });
        });
        pubBlock.append(el('p', { class: 'muted small', text: 'Після ручного завантаження вставте посилання на опубліковане відео:' }), form);
      }
      if (v.post_url) pubBlock.append(el('p', {}, 'Опубліковано: ', el('a', { href: v.post_url, target: '_blank', rel: 'noopener', text: v.post_url })));
    } else if (v.status === 'READY') {
      pubBlock.append(el('p', { class: 'muted', text: 'READY: натисніть «Запланувати / Export to Outbox». Для Camoufox кнопка запуску з’явиться в таблиці публікацій.' }));
    }

    const info = el('div', {},
      el('div', { class: 'row wrap' }, FW.badge(v.status), FW.qualityBadges(v), el('strong', { text: v.brand_name }),
        el('span', { class: 'muted small', text: (v.recipe_id === 'topic_autopilot' ? 'Topic Autopilot' : 'кліп ' + FW.fmtMs(v.clip_start_ms) + ' → ' + FW.fmtMs(v.clip_end_ms)) + ' · файл ' + FW.fmtSec(v.duration_sec) })),
      FW.qcReasons(v).length > 0 && el('p', { class: 'err', text: 'QC FAIL · ' + FW.qcReasons(v).join(' · ') }),
      el('h2', { text: 'Хук' }), el('div', { class: 'text-block', text: sc.hook_text || '—' }),
      el('h2', { text: 'Підпис' }), el('div', { class: 'text-block', text: [sc.caption_text, (sc.hashtags || []).join(' ')].filter(Boolean).join('\n\n') || '—' }),
      v.resolved_offer_url && el('p', { class: 'small offer' }, 'Посилання ', el('span', { class: 'mono', text: v.resolved_offer_url })),
      el('h2', { text: 'Субтитри (.ass) — клік переходить до репліки' }),
      el('p', { class: 'muted small', text: 'Перевірка синхрону: репліка підсвічується в момент, коли мала б звучати — порівняйте з мовою у плеєрі.' }),
      await renderCues(v, video),
      actions, pubBlock);
    if (seq === previewSeq) panel.replaceChildren(el('div', { class: 'preview-body' }, video, info));
  }

  function renderList() {
    const list = document.getElementById('variant-list');
    const ready = variants.filter((v) => v.video_path);
    if (!ready.length) { list.replaceChildren(el('li', { class: 'muted', text: 'Відрендерених роликів ще немає — запустіть Run на вкладці Pipeline.' })); return; }
    list.replaceChildren(...ready.map((v) => el('li', {
      class: v.id === selectedId ? 'active' : '',
      onclick: () => { selectedId = v.id; renderList(); renderPreview(v); },
    }, el('div', { class: 'row wrap' }, FW.badge(v.status), v.publication_status ? FW.badge(v.publication_status) : null, FW.qualityBadges(v)),
    el('strong', { text: v.brand_name }),
    el('span', { class: 'muted small', text: v.id + ' · ' + FW.fmtSec(v.duration_sec) }))));
  }

  FW.approve = async v => {
    const force = v.qc_status === 'FAILED';
    if (force && !confirm('QC FAILED · ' + v.id + '. Схвалити ролик попри виявлені дефекти?')) return false;
    await api('POST', '/api/variants/' + v.id + '/approve', { force });
    return true;
  };

  FW.confirmPost = async (id, url, resolve = false) => {
    const visibility = prompt('Вкажіть перевірену видимість поста · public / private / unlisted (YouTube)');
    if (!visibility) return false;
    const body = { url: url.trim(), visibility: visibility.trim() };
    if (resolve) Object.assign(body, { action: 'confirm', verified: true });
    await api('POST', '/api/publications/' + id + (resolve ? '/resolve' : '/confirm'), body);
    return true;
  };

  function resolution(p) {
    const button = (label, action) => FW.action(label, async () => {
      if (action === 'confirm') {
        const url = prompt(p.handle + ' · Вставте URL перевіреного поста на цьому акаунті');
        if (!url || !await FW.confirmPost(p.id, url, true)) return;
      } else {
        const warning = action === 'retry' ? 'Перевірено, що поста й чернетки немає. Дозволити повтор після перевірки сесії?'
          : 'Скасувати цей слот остаточно? Це не видалить пост на платформі.';
        if (!confirm(p.handle + ' · ' + p.id + ' · ' + warning)) return;
        await api('POST', '/api/publications/' + p.id + '/resolve', { action, verified: true });
      }
      FW.emit('refresh');
    });
    return el('div', { class: 'row wrap' }, button('Confirm Manual (URL)', 'confirm'),
      button('Allow Retry', 'retry'), button('Cancel Slot', 'cancel'));
  }

  function publish(p) {
    if (['CANCELLED', 'SUPERSEDED', 'PUBLISHED', 'DRAFT_UPLOADED'].includes(p.status)) return p.studio_visibility || '';
    if (p.health_status === 'COOLDOWN' && ['SCHEDULED', 'EXPORTED'].includes(p.status)) return FW.badge(p.health_status);
    if (p.status === 'ACTION_REQUIRED' || ((p.publish_mode === 'camoufox' || p.publish_mode === 'adb_android') && p.session_status === 'ACTION_REQUIRED')) {
      const box = el('div', { text: 'Перевірте результат у Studio / на пристрої та сесію акаунта. ' });
      if (p.screenshot) box.append(el('a', { href: '/media/publisher/' + p.account_id, target: '_blank', rel: 'noopener', text: 'Останній скріншот акаунта' }));
      if (p.error_code) box.append(FW.badge(p.error_code));
      if (p.status === 'ACTION_REQUIRED') {
        box.append(resolution(p));
        if (p.publish_mode !== 'manual_outbox') box.append(el('small', { text: p.publish_mode === 'adb_android'
          ? 'Після перевірки пристрою поверніть ONLINE та збережіть прив’язку акаунта.'
          : 'Після перевірки відновіть сесію через Login у Brands & Accounts.' }));
      }
      return box;
    }
    if ((p.publish_mode !== 'camoufox' && p.publish_mode !== 'adb_android') || !['EXPORTED', 'SCHEDULED'].includes(p.status)) return '';
    if (p.session_status !== 'ACTIVE') return FW.badge(p.session_status);
    const modes = ['private', p.platform === 'youtube' ? 'unlisted' : 'draft', 'public'];
    const choice = el('select', {}, modes.map(v => el('option', { value: v, text: v, selected: v === (p.studio_visibility || p.default_visibility) })));
    const label = p.publish_mode === 'adb_android' ? 'Опублікувати (ADB)' : 'Опублікувати (Camoufox)';
    const btn = el('button', { class: 'btn small', text: label });
    btn.onclick = () => FW.busy(btn, async () => {
      if (!confirm(p.handle + ' · ' + p.id + ' · ' + choice.value + ' — запустити публікацію?')) return;
      FW.track(await api('POST', '/api/publications/' + p.id + '/publish', { visibility: choice.value }));
    });
    return el('div', {}, choice, btn);
  }

  async function show() {
    const seq = ++loadSeq;
    try {
      const [vs, pubs] = await Promise.all([api('GET', '/api/variants'), api('GET', '/api/publications')]);
      if (seq !== loadSeq) return;
      variants = vs;
      renderList();
      const sel = variants.find((v) => v.id === selectedId);
      if (sel?.video_path) renderPreview(sel);
      else if (selectedId) clearPreview('Очікування нового рендера…');
      FW.calendar(vs, publish);
      FW.mount('publications-table', FW.table([
        { label: 'ID', render: (p) => el('span', { class: 'mono', text: p.id }) },
        { label: 'Бренд', render: (p) => p.brand_name },
        { label: 'Акаунт', render: (p) => p.platform + ' ' + p.handle },
        { label: 'Статус', render: (p) => FW.badge(p.status) },
        { label: 'Рекомендований час', render: (p) => FW.fmtTime(p.scheduled_at) },
        { label: 'Studio', render: publish },
        { label: 'URL / помилка', cls: 'err', render: (p) => (p.post_url ? el('a', { href: p.post_url, target: '_blank', rel: 'noopener', text: p.post_url }) : p.error_reason) },
      { label: 'CTA', render: p => p.tracking_url ? FW.action('Копіювати', async () => {
        await navigator.clipboard.writeText(p.tracking_url);
        FW.toast('Посилання скопійовано');
      }) : '—' },
        { label: '', render: (p) => (p.status === 'FAILED' ? FW.retryButton('publication', p.id) : '') },
      ], pubs, 'Публікацій ще немає.'));
    } catch (e) { FW.toast(e.message, 'error'); }
  }

  document.addEventListener('DOMContentLoaded', () => {
    document.getElementById('export-btn').addEventListener('click', (e) => FW.busy(e.target, async () => {
      const s = await api('POST', '/api/outbox/export');
      FW.toast('Експортовано: ' + s.publications_exported + ', з помилкою: ' + s.publications_failed, s.publications_failed ? 'error' : 'ok');
      show();
    }));
  });
  FW.registerTab('outbox', show);
})();
