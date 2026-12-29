'use strict';
// Kept versions of a video. A version comes back as a whole or not at all, and success is shown only after the reply.
(() => {
  const { box, btn, small } = FW;
  const path = (v, tail = '') => 'variants/' + encodeURIComponent(v.id) + '/revisions' + tail;

  const contents = rec => rec.has_video ? 'відео з озвученням, титрами й обкладинкою' : rec.draft ? 'чернетка тексту' : 'лише текст';

  FW.videoVersionsDrawer = async v => {
    const d = FW.drawer('Історія версій');
    const again = () => { d.close(); return FW.videoVersionsDrawer(v); };
    const keep = btn('Зберегти поточну версію', async () => {
      await FW.send(path(v, '/snapshot'), { summary: 'Збережено вручну' }, 'Версію збережено');
      again();
    }, 'download', 'small');

    const restore = async (rec, seen) => {
      if (!await FW.confirm('Повернути цю версію?',
        'Повернуться текст, відео, озвучення, титри й обкладинка. Поточна версія спершу збережеться в історії. Після повернення ролик перевіряється заново.', 'Повернути')) return;
      const out = await FW.send(path(v, '/' + encodeURIComponent(rec.id) + '/restore'), { seen });
      FW.toast(out.check_note || 'Чернетку тексту повернуто', out.check === 'waiting' ? 'warn' : 'ok');
      d.close();
      await FW.refresh();
    };

    const LIMIT = 'Зберігаються 10 останніх версій ролика, старіші прибираються самі.';
    await FW.readDrawer(d, async () => {
      const res = await FW.get(path(v));
      const items = res.revisions || [];
      if (!items.length) {
        return box('stack', FW.empty('Збережених копій ще немає'),
          small('Перед зміною ролика програма збереже поточну версію сама. ' + LIMIT), box('row', keep));
      }
      return box('stack',
        small(res.replaceable
          ? 'Повернення версії не публікує ролик і нічого не надсилає.'
          : 'Зараз версію не можна повернути: ролик у роботі, запланований або вже опублікований. Заплановану публікацію спершу зніміть із розкладу в календарі.'),
        FW.lines(...items.map(rec => FW.line('layers', rec.summary || 'Збережена версія',
          [FW.when(rec.created_at), rec.actor, rec.whole ? contents(rec) : 'повернути не можна: ' + rec.why].filter(Boolean).join(' · '),
          rec.whole && res.replaceable && btn('Повернути', () => restore(rec, res.seen), 'refresh', 'small')))),
        small(LIMIT),
        box('row', keep));
    });
  };
})();
