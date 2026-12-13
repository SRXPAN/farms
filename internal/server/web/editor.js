'use strict';
(function () {
  const { api, el, action } = FW;
  const modal = document.getElementById('story-editor');

  function sceneRow(scene, i, choices) {
    const text = el('textarea', { rows: 3, required: true, maxlength: 1500, text: scene.narration });
    const image = el('img', { alt: 'Шот сцени ' + (i + 1) });
    const select = el('select', { required: true, 'aria-label': 'Шот сцени ' + (i + 1) },
      el('option', { value: '', text: 'Виберіть чистий шот' }),
      choices.map(c => el('option', { value: c.id, text: c.id + ' · ' + FW.fmtSec(c.duration_ms / 1000) + ' · ' + (c.tags || []).join(', ') })));
    select.value = scene.shot_id;
    select.onchange = () => {
      image.hidden = !select.value;
      if (select.value) image.src = '/media/shot/' + encodeURIComponent(select.value) + '/thumb';
      scene.shot_id = select.value;
    };
    select.onchange();
    text.oninput = () => { scene.narration = text.value; };
    return el('div', { class: 'scene' }, el('div', {}, image, select),
      el('label', {}, 'Сцена ' + (i + 1) + ' · озвучка', text));
  }

  async function open(v) {
    const path = '/api/variants/' + v.id + '/storyboard';
    const { edit, angle, choices } = await api('GET', path);
    document.querySelector('#preview video')?.pause();
    const hook = el('input', { value: edit.hook_text, required: true, maxlength: 300 });
    const caption = el('textarea', { text: edit.caption_text, rows: 2, required: true, maxlength: 2200 });
    const problem = el('div', { class: 'err', role: 'alert' });
    const submit = el('button', { class: 'btn primary', text: 'Зберегти та перерендерити' });
    const close = action('Закрити', () => modal.close());
    const form = el('form', {},
      el('header', { class: 'card-head' }, el('div', {}, el('h2', { id: 'story-title', text: 'Кадрівка · ' + angle }),
        el('div', { class: 'muted small', text: v.brand_name + ' · ' + v.id })), close),
      el('div', { class: 'story-fields' }, el('label', {}, 'Хук', hook), el('label', {}, 'Підпис', caption)),
      el('p', { class: 'muted small', text: 'Виберіть різні чисті шоти. Рендер замінить прев’ю лише цього варіанта.' }),
      edit.scenes.map((sc, i) => sceneRow(sc, i, choices)),
      el('footer', { class: 'card-head' }, problem, submit));
    form.onsubmit = async e => {
      e.preventDefault();
      if (new Set(edit.scenes.map(s => s.shot_id)).size !== edit.scenes.length) {
        problem.textContent = 'Повтор шоту. Виберіть різні кадри.'; return;
      }
      problem.textContent = '';
      submit.disabled = true;
      try {
        const run = await api('PUT', path, { ...edit, hook_text: hook.value, caption_text: caption.value });
        modal.close();
        FW.track(run);
      } catch (err) { problem.textContent = err.message; }
      finally { submit.disabled = false; }
    };
    modal.replaceChildren(form);
    modal.showModal();
  }

  FW.openStory = open;
  FW.editButton = v => v.recipe_id === 'topic_autopilot' && !v.publication_id &&
    ['MUTATED', 'REVIEW_BUFFER', 'READY'].includes(v.status) &&
    action('Редагувати кадрівку', () => open(v));
})();
