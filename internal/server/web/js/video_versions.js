'use strict';
// Version history and non-destructive rollback for a video variant (UX4).
(() => {
  const { el, box, btn, small } = FW;

  FW.videoVersionsDrawer = async v => {
    const d = FW.drawer('Історія версій');
    await FW.readDrawer(d, async () => {
      const res = await FW.get('variants/' + encodeURIComponent(v.id) + '/revisions');
      const items = res?.revisions || [];
      if (!items.length) {
        return box('stack',
          FW.empty('Збережених копій ще немає'),
          small('Перед зміною ролика програма автоматично збереже попередню версію.'),
          box('row', btn('Зберегти поточну версію', async () => {
            await FW.send('variants/' + encodeURIComponent(v.id) + '/revisions/snapshot', { summary: 'Ручний знімок автора' }, 'Версію збережено');
            d.close();
            FW.videoVersionsDrawer(v);
          }, 'download', 'small')));
      }
      return box('stack',
        small('Відкат локального монтажу створює знімок поточної версії, не запускає зовнішніх запитів і не скасовує попередньої публікації.'),
        FW.lines(...items.map(rec => FW.line('layers', rec.summary || 'Збережена версія',
          [FW.when(rec.created_at), rec.actor || 'Автор', rec.has_video ? 'MP4 збережено' : 'Лише текст'].join(' · '),
          btn('Повернути', async () => {
            if (!await FW.confirm('Повернути цю версію?', 'Поточний стан спершу збережеться в історії. Зовнішні публікації не зміняться.', 'Повернути')) return;
            const out = await FW.send('variants/' + encodeURIComponent(v.id) + '/revisions/' + encodeURIComponent(rec.id) + '/restore', {}, 'Версію відновлено');
            if (out?.external_note) FW.toast(out.external_note, 'ok');
            d.close();
            await FW.refresh();
          }, 'refresh', 'small')))));
    });
  };
})();
