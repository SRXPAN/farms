'use strict';
// One reading of the scripts for the card, the inspector and the studio of the node «Сценарій».
// The current job, the drafts and the last text come from the core (GET /api/script/state), never
// from events or from the name of a run.
(() => {
  const { el, data: D } = FW;
  const EMPTY = { active_job: null, brands: {} };
  const read = () => (D['script/state'] && !Array.isArray(D['script/state']) ? D['script/state'] : EMPTY);
  const ofBrand = (job, brand) => Boolean(job) && (!brand || !job.brand_ids?.length || job.brand_ids.includes(brand));

  // { job, count, drafts, last, sec }: of one brand, or of the whole farm without a brand. «last» is the script
  // every view shows: the newest draft, and only without drafts the newest text of a finished video.
  FW.scriptState = (brand = FW.brand) => {
    const { active_job: active, brands } = read();
    const own = (brand ? [brands[brand]] : Object.values(brands)).filter(Boolean);
    const newest = rows => rows.sort((a, b) => String(b.updated_at).localeCompare(String(a.updated_at)));
    const drafts = newest(own.flatMap(b => b.drafts));
    return {
      job: ofBrand(active, brand) ? active : null,
      count: own.reduce((sum, b) => sum + b.drafts_count, 0),
      drafts, last: drafts[0] || newest(own.map(b => b.last).filter(Boolean))[0] || null,
      sec: new Set(own.map(b => b.format_sec)).size === 1 ? own[0].format_sec : 0
    };
  };
  // How many accepted shots a text for this topic takes. With fewer the core looks for footage first.
  FW.scriptShots = topic => {
    const brand = (D.brands || []).find(b => b.id === topic.brand_id);
    return read().min_shots?.[topic.target_duration_preset || brand?.target_duration_preset] || topic.min_clean_shots || 8;
  };
  FW.scriptName = d => FW.human(d?.hook || d?.angle || d?.source_title || '') || 'Сценарій';
  FW.draftsLabel = n => FW.count(n, 'чернетка', 'чернетки', 'чернеток');
  FW.scriptJobLine = job => [FW.human(job.title), job.stage_label].filter(Boolean).join(' · ');
  // The length of one model call is unknown: the bar then only shows that the work goes on.
  FW.scriptBar = job => {
    const known = job.progress_pct != null;
    const fill = el('i');
    if (known) fill.style.width = Math.max(4, job.progress_pct) + '%';
    return el('div', { class: 'script-bar' + (known ? '' : ' endless'), role: 'progressbar', 'aria-label': FW.scriptJobLine(job),
      'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-valuenow': known ? job.progress_pct : null }, fill);
  };
  FW.scriptChanged = async job => {
    // The end of a job arrives together with its draft: the old hook must not flash in between.
    if (!job) FW.changed();
    if (!job) await FW.load('script/state').catch(() => {});
    D['script/state'] = { ...read(), active_job: job };
    FW.emit('script', job);
    FW.backgroundRefresh?.();
  };
})();
