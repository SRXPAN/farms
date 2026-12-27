'use strict';
// What published videos of the same age and genre say about their parts, and what an accepted video costs. A number
// nobody has measured stays «немає даних», and a small sample never names a winner.
(() => {
  const { el, box, num } = FW;
  const NONE = 'немає даних';
  const AGES = [[24, '1 доба', 'добу'], [72, '3 доби', '3 доби'], [168, '7 діб', '7 діб']];
  const TRAITS = { hook: 'Початок', show: 'Показ', voice: 'Голос', host: 'Ведучий', length: 'Тривалість', pace: 'Темп монтажу', cta: 'Заклик' };
  const VALUES = { hook: { question: 'питання', claim: 'твердження' }, show: { shots: 'кадри', host: 'ведучий', mixed: 'змішаний' },
    pace: { fast: 'швидкий', even: 'рівний', calm: 'спокійний' }, cta: { 0: 'без заклику', 1: 'із закликом' } };
  const say = (trait, value) => VALUES[trait]?.[value] || (trait === 'length' && FW.label(value, value)) || value || (trait === 'host' ? 'без ведучого' : 'не задано');
  const share = v => (v > 0 ? '+' : '') + num(Math.round(v * 100)) + ' %';
  const points = bp => (bp > 0 ? '+' : '') + num(Math.round(bp / 10) / 10) + ' п.п.';

  const verdict = (r, unit, min) => r.state === 'few' ? ['Замало відео: потрібно по ' + min, '']
    : r.state === 'better' ? [`Краще «${say(r.trait, r.b.value)}»: ${unit(r.diff)}, межі ${unit(r.low)} … ${unit(r.high)}`, 'ok']
      : ['Різниця може бути випадковою', ''];
  function comparison(r, what, unit, min) {
    const [platform, brand, genre] = r.group.split('|'), [text, tone] = verdict(r, unit, min);
    return el('li', { class: tone }, box('fmt-pair', el('strong', {}, TRAITS[r.trait] + ' · ' + what), el('small', {}, [FW.genreName(genre), FW.label(platform), !FW.brand && FW.brandName(brand)].filter(Boolean).join(' · '))),
      el('span', {}, [r.a, r.b].map(s => say(r.trait, s.value) + ' (' + num(s.n) + ')').join(' проти ')), el('small', { class: tone }, text));
  }

  let hours = 24;
  FW.formatResults = async () => {
    const data = await FW.get('analytics/formats' + (FW.brand ? '?brand=' + encodeURIComponent(FW.brand) : ''));
    const host = box('pg-stack fmt-body');
    const seen = v => v == null ? el('span', { class: 'muted' }, NONE) : num(Math.round(v));
    const draw = () => {
      const age = data.ages.find(a => a.hours === hours);
      const pairs = [...age.views.map(r => comparison(r, 'перегляди', share, data.min_sample)), ...age.retention.map(r => comparison(r, 'утримання', points, data.min_sample))];
      host.replaceChildren(...[
        age.groups.length ? FW.table(['Жанр', 'Відео', 'Перегляди, медіана', 'Утримання', 'Підписники, ±'], age.groups.map(g => [
          box('table-name', FW.icon(g.platform, 16), el('span', { class: 'ellipsis' }, FW.genreName(g.genre)), !FW.brand && el('small', {}, FW.brandName(g.brand_id))), num(g.videos), seen(g.median_views),
          g.median_retention_bp == null ? seen(null) : num(Math.round(g.median_retention_bp / 10) / 10) + ' % (' + num(g.with_retention) + ')', seen(g.median_subscribers)]))
          : FW.empty('Немає публічних відео з виміром через ' + AGES.find(([h]) => h === hours)[2]),
        pairs.length > 0 && el('ul', { class: 'fmt-pairs' }, pairs)].filter(Boolean));
    };
    draw();
    const tabs = FW.studioKit.segmented('Вік відео', AGES.map(([h, title]) => [String(h), title]), String(hours), v => { hours = Number(v); draw(); });
    return FW.panel({ title: 'Що працює', note: 'Відео одного віку й жанру, різниця лише в одній ознаці', actions: [tabs] }, host,
      el('small', { class: 'fmt-note' }, [data.skipped > 0 && FW.count(data.skipped, 'відео без опису або виміру не враховано', 'відео без опису або виміру не враховано', 'відео без опису або виміру не враховано'),
        'Немає джерела даних: ' + data.no_source.join(', ')].filter(Boolean).join('. ')));
  };

  const usd = micro => micro == null ? 'невідомо' : micro === 0 ? '0 $' : (micro / 1e6).toLocaleString('uk-UA', { style: 'currency', currency: 'USD', maximumFractionDigits: 4 });
  FW.acceptedCost = async month => {
    const c = await FW.get('economics/videos?month=' + encodeURIComponent(month));
    const per = c.accepted === 0 ? 'не визначено' : usd(c.per_accepted);
    const line = (title, value, note) => FW.line(null, title, note || null, el('b', {}, value));
    return FW.panel({ title: 'Скільки коштує прийняте відео', note: 'Разом із невдалими спробами' }, FW.kpis(
      FW.kpi('За одне прийняте', per, { note: c.accepted === 0 ? 'Прийнятих відео ще немає' : c.unpriced > 0 && 'Є виклики без ціни' }),
      FW.kpi('Прийнято', num(c.accepted) + ' із ' + num(c.videos), { note: c.failed > 0 && 'Не вийшло: ' + num(c.failed) }),
      FW.kpi('Токени', c.tokens == null ? 'невідомо' : num(c.tokens)), FW.kpi('Усі виклики ШІ', usd(c.total_micro))),
    FW.lines([line('Виклики ШІ', num(c.calls), 'локальних ' + num(c.local) + ', з помилкою ' + num(c.refused_calls)), line('Відповіді з кешу', num(c.cache_hits), 'без виклику моделі'),
      line('Автоматичні виправлення', num(c.repairs)), line('Готове відео', FW.duration(c.accepted_sec) || '0 с')]));
  };
})();
