'use strict';
// Bookmarks, phrases and checks of the video review. «Збережено» follows the answer of the core, never the click.
// What was not written stays on the screen and on this PC, so a closed window or a lost connection takes nothing.
(() => {
  const { btn, small, box } = FW;
  const KEY = 'fastcore.review.drafts', KEEP = 20;
  const drafts = () => FW.store.read(KEY, {}) || {};
  const setDraft = (id, value) => {
    const rest = Object.entries(drafts()).filter(([key]) => key !== id);
    FW.store.write(KEY, Object.fromEntries((value ? [...rest, [id, value]] : rest).slice(-KEEP)));
  };

  // read() returns what is on the screen now, reload() shows what the core has.
  // saved is null when the core did not answer: then the first write asks it again and never goes over unseen notes.
  FW.reviewNotes = (id, saved, { read, reload, cut = '' }) => {
    const path = 'variants/' + encodeURIComponent(id) + '/notes';
    const node = box('vr-saved');
    node.setAttribute('role', 'status');
    let revision = saved?.revision || '', base = saved?.updated_at || '', wanted = 0, written = 0, running = null;

    const show = (state, text, ...actions) => {
      node.dataset.state = state;
      node.replaceChildren(small(text), ...actions);
    };
    async function send() {
      while (written < wanted) {
        const at = wanted, body = read();
        show('saving', 'Зберігаємо…');
        try {
          if (!revision) {
            const fresh = await FW.get(path);
            if (fresh.updated_at) throw Object.assign(Error('Для цього відео вже є збережені правки, раніше вони не прочиталися'), { status: 409 });
            revision = fresh.revision;
          }
          const note = await FW.send(path, { ...body, revision, base }, null, 'PUT');
          base = note.updated_at;
          revision = note.revision;
          written = at;
        } catch (error) {
          setDraft(id, { revision, base, cut, ...body });
          if (error.status === 409) show('conflict', 'Не збережено. ' + FW.errorText(error).replace(/\.$/, '') + '. Ваші правки лишилися тут', btn('Показати збережене', take, 'refresh', 'small'),
            btn('Залишити мої', over, null, 'small'));
          else show('failed', 'Не збережено. ' + FW.errorText(error).replace(/\.$/, '') + '. Правки лишилися тут', btn('Повторити', () => save(), 'refresh', 'small'));
          return false;
        }
      }
      setDraft(id, null);
      show('saved', 'Збережено');
      return true;
    }
    // Several quick changes make one queue: the last state wins, two writes never cross.
    const save = () => {
      wanted++;
      running ||= send().finally(() => { running = null; });
      return running;
    };
    async function take() {
      setDraft(id, null);
      await reload();
    }
    async function over() {
      const fresh = await FW.get(path);
      // Another cut has other phrases: the old ones do not fit it.
      if (revision && fresh.revision !== revision) return FW.toast('Відео вже має нову редакцію, а правки зроблено для попередньої', 'warn');
      base = fresh.updated_at;
      revision = fresh.revision;
      await save();
    }
    if (!saved) show('failed', 'Збережені правки не прочиталися', btn('Прочитати ще раз', () => reload(), 'refresh', 'small'));
    return { node, save, saved: () => written === wanted };
  };
  // Unsaved work of the same revision comes back with the next opening. When the core did not name the revision, then
  // or now, the phrases of the video tell whether it is the same cut.
  FW.reviewNotes.draft = (id, revision, cut = '') => {
    const d = drafts()[id];
    if (!d) return null;
    return (d.revision && revision ? d.revision === revision : cut && d.cut === cut) ? d : null;
  };
})();
