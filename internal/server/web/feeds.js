'use strict';
(function () {
  const { el, api } = FW;
  const PROVIDERS = [
    ['gamerpower', 'GamerPower (роздачі ігор)'],
    ['steam_news', 'Steam News (AppID)'],
    ['hackernews', 'Hacker News (AI/Tech)'],
    ['reddit_json', 'Reddit (.json сабредіт)'],
    ['google_trends_rss', 'Google Trends RSS (GEO)'],
  ];

  async function renderFeeds() {
    const box = document.getElementById('feeds-card');
    if (!box) return;
    try {
      const [data, brands] = await Promise.all([api('GET', '/api/feeds'), api('GET', '/api/brands')]);
      const brandOpts = (brands || []).map((b) => el('option', { value: b.id, text: b.name + ' (' + b.language + ')' }));
      const selBrand = el('select', { name: 'brand_id', required: true }, ...brandOpts);
      const selProv = el('select', { name: 'provider', required: true }, ...PROVIDERS.map(([v, t]) => el('option', { value: v, text: t })));
      const inpTarget = el('input', { name: 'target', placeholder: 'Target (напр. 730, artificial, pc)' });
      const inpGeo = el('input', { name: 'geo', value: 'US', maxlength: 2, class: 'count-input', placeholder: 'GEO' });
      const addBtn = el('button', { class: 'btn small', type: 'submit', text: 'Додати фід' });
      const pollBtn = el('button', { class: 'btn small primary', type: 'button', text: 'Опитати фіди' });

      const form = el('form', { class: 'row wrap' }, selBrand, selProv, inpTarget, inpGeo, addBtn, pollBtn);
      form.onsubmit = async (e) => {
        e.preventDefault();
        await FW.busy(addBtn, async () => {
          await api('POST', '/api/feeds', {
            brand_id: selBrand.value,
            provider: selProv.value,
            target: inpTarget.value.trim(),
            geo: inpGeo.value.trim().toUpperCase() || 'US',
            poll_interval_min: 180,
          });
          FW.toast('Фід додано');
          renderFeeds();
        });
      };
      pollBtn.onclick = async () => {
        await FW.busy(pollBtn, async () => {
          const rep = await api('POST', '/api/feeds/poll', { auto_draft: false });
          FW.toast('Опитано: ' + rep.polled + ', нових: ' + rep.added);
          renderFeeds();
        });
      };

      const feedTbl = FW.table([
        { label: 'Бренд', render: (f) => el('span', { class: 'mono', text: f.brand_id }) },
        { label: 'Джерело', render: (f) => f.provider + (f.target ? ' · ' + f.target : '') + ' (' + f.geo + ')' },
        { label: 'Статус', render: (f) => FW.badge(f.status) },
        { label: 'Останній опрос', render: (f) => FW.fmtTime(f.last_polled_at) || '—' },
        { label: 'Помилка', cls: 'err', render: (f) => f.last_error || '' },
        {
          label: '', render: (f) => el('div', { class: 'row' },
            el('button', {
              class: 'btn small ghost', text: f.status === 'ACTIVE' ? 'Пауза' : 'Активувати',
              onclick: async () => {
                await api('PUT', '/api/feeds/' + f.id, { status: f.status === 'ACTIVE' ? 'PAUSED' : 'ACTIVE' });
                renderFeeds();
              },
            }),
            el('button', {
              class: 'btn small ghost', text: 'Видалити',
              onclick: async () => {
                await api('DELETE', '/api/feeds/' + f.id);
                renderFeeds();
              },
            }),
          ),
        },
      ], data.feeds || [], 'Додайте безкоштовний фід трендів/новин ($0), щоб отримувати свіжі інфоприводи.');

      const itemsTbl = FW.table([
        { label: 'Джерело', render: (it) => it.provider },
        {
          label: 'Інфопривід', render: (it) => it.url
            ? el('a', { href: it.url, target: '_blank', rel: 'noopener', text: it.title })
            : it.title,
        },
        { label: 'Статус', render: (it) => FW.badge(it.status) },
        {
          label: '', render: (it) => it.status === 'PROMOTED'
            ? el('span', { class: 'muted small mono', text: it.topic_id || 'PROMOTED' })
            : el('div', { class: 'row' },
              el('button', {
                class: 'btn small', text: 'У чернетку теми',
                onclick: async () => {
                  await api('POST', '/api/feeds/items/' + it.id + '/promote');
                  FW.toast('Створено чернетку теми');
                  renderFeeds();
                  if (FW.tabs.topics) FW.tabs.topics();
                },
              }),
              el('button', {
                class: 'btn small ghost', text: 'Сховати',
                onclick: async () => {
                  await api('POST', '/api/feeds/items/' + it.id + '/dismiss');
                  renderFeeds();
                },
              }),
            ),
        },
      ], (data.items || []).slice(0, 15), 'Натисніть «Опитати фіди», щоб підтягнути свіжі події.');

      box.replaceChildren(
        el('div', { class: 'card-head' }, el('h2', { text: 'Авто-інфоприводи та тренди ($0 Open-Source Feeds)' })),
        form,
        feedTbl,
        el('h3', { text: 'Свіжі події' }),
        itemsTbl,
      );
    } catch (err) {
      box.replaceChildren(el('p', { class: 'err', text: 'Фіди: ' + err.message }));
    }
  }

  FW.feeds = renderFeeds;
})();
