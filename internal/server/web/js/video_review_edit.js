'use strict';
// Separate SRT/VTT phrase editing vs confirmed video revision rebuild ("Змінити ролик") (UX3).
(() => {
  const { el, box, btn, small, callout } = FW;
  const enc = encodeURIComponent;
  const fmt = t => Math.floor(t / 60) + ':' + String(Math.floor(t % 60)).padStart(2, '0');
  const said = text => text.replace(/\s+/g, ' ').trim();

  // The version on the screen stays in «Історія версій». Without this copy nothing is rebuilt.
  FW.keepRevision = v => FW.send('variants/' + enc(v.id) + '/revisions/snapshot', { summary: 'Збережено перед зміною ролика' });

  // The text of the first video lives on its own step too: both must tell the same words.
  async function keepOwnText(v, cues, original) {
    const own = await FW.get('first-run').catch(() => null);
    if (own?.variant !== v.id || !own.text) return;
    const { scenes, lost } = FW.phrasesToScenes(cues, original, [own.text]);
    if (!lost.length) await FW.send('first-run', { text: scenes[0] }, null, 'PUT').catch(() => { lost.push(-1); });
    if (lost.length) FW.toast('Відео зміниться, але на кроці «Текст» лишився попередній варіант. Виправте його там перед наступним створенням', 'warn');
  }

  const compare = (name, before, after) => box('ux-err-box', small(name), small('Було: ' + before), el('strong', {}, 'Стало: ' + (after || 'порожньо')));

  FW.videoReviewEdit = {
    editCue(cue, originalText, onApply) {
      const d = FW.drawer('Виправити субтитри');
      const area = FW.area('wording', cue.text, 3, { maxlength: 300, required: true });
      FW.unsaved(d, () => said(area.value) !== said(cue.text));
      d.body.append(
        small(`${fmt(cue.start)} – ${fmt(cue.end)}`),
        FW.field('Текст фрази', area),
        small('Зміни потраплять лише в окремий файл SRT/VTT. Озвучка та відео MP4 залишаться без змін.'));
      d.foot.append(
        btn('Оригінал', () => { area.value = originalText; area.focus(); }, null, 'small ghost'),
        btn('Скасувати', () => d.close(), null, 'small'),
        FW.primary('Застосувати', () => {
          const val = said(area.value);
          if (!val) return area.focus();
          d.close();
          return onApply(val);
        }));
      area.focus();
    },

    async confirmRebuild(v, cues, original) {
      const edits = cues.flatMap((c, i) => c.text !== original[i] ? [i] : []);
      if (!edits.length) return FW.openStory(v); // nothing to carry over: the text and the shots are changed there
      const d = FW.drawer('Змінити ролик');
      const inEditor = narrations => btn('Відкрити текст і кадри', () => { d.close(); FW.openStory(v, narrations); }, 'edit', 'small');
      await FW.readDrawer(d, async () => {
        const { edit } = await FW.get('variants/' + enc(v.id) + '/storyboard');
        const before = edit.scenes.map(s => s.narration || ''), plan = FW.phrasesToScenes(cues, original, before);
        const lost = plan.lost.map(i => compare('Фраза ' + fmt(cues[i].start), original[i], cues[i].text));
        const empty = plan.scenes.findIndex(text => !text);
        if (lost.length || empty >= 0) {
          d.foot.replaceChildren(btn('Скасувати', () => d.close(), null, 'small'), inEditor(plan.scenes));
          return box('stack', callout(lost.length ? 'Ці фрази не вдалося знайти в тексті сцен. Внесіть їх у редакторі, решту змін уже підставлено' :
            `Сцена ${empty + 1} лишилася б без тексту. Напишіть, що в ній сказати`, 'warn'), ...lost);
        }
        const notice = box('stack');
        notice.setAttribute('role', 'alert');
        const make = async () => {
          notice.replaceChildren();
          try {
            if (FW.run?.running) throw Error('Програма зараз зайнята: ' + FW.job(FW.run));
            await FW.keepRevision(v);
            await FW.send('variants/' + enc(v.id) + '/storyboard', { revision: edit.revision, hook_text: edit.hook_text, caption_text: edit.caption_text,
              scenes: edit.scenes.map((s, i) => ({ shot_id: s.shot_id, narration: plan.scenes[i] })) }, 'Робимо нову редакцію. Попередня лишилася в історії версій', 'PUT');
          } catch (error) {
            notice.replaceChildren(callout('Нову редакцію не створено. ' + FW.errorText(error).replace(/\.$/, '') + '. Ваші зміни фраз лишилися в перегляді', 'bad'));
            return;
          }
          await keepOwnText(v, cues, original);
          FW.closeAll();
          await FW.refresh();
        };
        d.foot.replaceChildren(btn('Скасувати', () => d.close(), null, 'small'), inEditor(plan.scenes), FW.primary('Створити нову редакцію', make, 'edit'));
        return box('stack', notice,
          el('p', {}, `Змінених фраз: ${edits.length}. Вони увійдуть у сценарій, а теперішня версія відео залишиться в історії.`),
          ...plan.changed.map(i => compare('Сцена ' + (i + 1), before[i], plan.scenes[i])),
          box('stack', el('strong', {}, 'Що зробиться знову'), el('ul', {}, ['Озвучка нового тексту', 'Монтаж MP4 і субтитри', 'Перевірка якості'].map(s => el('li', {}, s)))),
          small('Пошук кадрів і написання сценарію не повторюються, платних запитів не буде. Якщо для бренду вибрано онлайн-голос, новий текст отримає його сервіс.'),
          v.status === 'READY' && small('Відео треба буде схвалити ще раз.'));
      });
    }
  };
})();
