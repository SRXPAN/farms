'use strict';
// Separate SRT/VTT phrase editing vs confirmed video revision rebuild ("Змінити ролик") (UX3).
(() => {
  const { el, box, btn, small } = FW;
  const fmt = t => Math.floor(t / 60) + ':' + String(Math.floor(t % 60)).padStart(2, '0');

  FW.videoReviewEdit = {
    editCue(cue, originalText, onApply) {
      const d = FW.drawer('Виправити субтитри');
      const area = FW.area('wording', cue.text, 3, { maxlength: 300, required: true });
      d.body.append(
        small(`${fmt(cue.start)} – ${fmt(cue.end)}`),
        FW.field('Текст фрази', area),
        small('Зміни потраплять лише в окремий файл SRT/VTT. Озвучка та відео MP4 залишаться без змін.'));
      d.foot.append(
        btn('Оригінал', () => { area.value = originalText; area.focus(); }, null, 'small ghost'),
        btn('Скасувати', () => d.close(), null, 'small'),
        FW.primary('Застосувати', () => {
          const val = area.value.replace(/\s+/g, ' ').trim();
          if (!val) return area.focus();
          d.close();
          onApply(val);
        }));
      area.focus();
    },

    async confirmRebuild(v, cues, originalCues) {
      const diffs = cues
        .map((c, i) => ({ i, before: originalCues[i] || '', after: c.text }))
        .filter(x => x.before !== x.after);
      const d = FW.drawer('Змінити ролик');
      const voiceChanged = diffs.length > 0;
      const stages = voiceChanged
        ? ['Переозвучка змінених фраз', 'Новий монтаж MP4 і субтитрів', 'Повторна перевірка якості']
        : ['Новий монтаж MP4 (голос без змін)', 'Повторна перевірка якості'];
      d.body.append(
        el('p', {}, voiceChanged
          ? `Знайдено ${diffs.length} змін у тексті. Створиться нова редакція, а попередній збережений файл залишиться на диску.`
          : 'Текст не змінювався. Повторна озвучка не потрібна.'),
        box('stack', el('strong', {}, 'Що оновиться'), el('ul', {}, stages.map(s => el('li', {}, s)))),
        diffs.length > 0 && box('stack', el('strong', {}, 'Різниця тексту'),
          ...diffs.slice(0, 8).map(x => box('ux-err-box', small(`Було: ${x.before}`), el('strong', {}, `Стало: ${x.after}`)))),
        small('Вартість: $0 (локальна обробка на цьому ПК). Попередній дозвіл на публікацію буде знято до нової перевірки.'));
      d.foot.append(
        btn('Скасувати', () => d.close(), null, 'small'),
        FW.primary('Створити нову редакцію', async () => {
          d.close();
          await FW.send('variants/' + encodeURIComponent(v.id) + '/revisions/snapshot', { summary: 'Збережено перед зміною ролика' });
          FW.openStory?.(v);
        }, 'edit'));
    }
  };
})();
