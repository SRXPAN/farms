'use strict';
// Plain Ukrainian error translator and unified job/failure card (UX4/F03, F12).
(() => {
  const { el, box, btn, small, icon } = FW;

  FW.uxError = (raw, language = 'uk-UA') => {
    const s = String(raw?.message || raw || '');
    const low = s.toLowerCase();
    if (/dpapi|vault|cryptprotect|захистила ключ|сховище ключів/.test(low)) {
      return {
        code: 'FR-VAULT-DPAPI',
        title: 'Ключ не збережено',
        message: 'Ключ не збережено. Перевірте доступ до захищеного сховища цього користувача',
        saved: 'Попередній робочий ключ і чернетки не змінено.',
        actionLabel: 'Перевірити доступ',
        run: () => FW.openSystemTab('integrations', 'vault')
      };
    }
    if (/(piper|kokoro|tts|voice|голос|\.onnx)/.test(low) && /(permissionerror|errno 13|access is denied|not found|не вдалося|відсутн)/.test(low)) {
      const lang = /^uk/i.test(language) || /uk-ua|україн|uk\.onnx/.test(low) ? 'український' : 'обраний';
      return {
        code: 'FR-VOICE-IO',
        title: 'Голос недоступний',
        message: `Не вдалося прочитати ${lang} голос. Ваш текст збережено`,
        saved: 'Текст і кліпи збережено. Після перевірки повториться лише озвучка.',
        actionLabel: 'Перевірити голос',
        run: () => FW.openSystemTab('setup', 'voice-uk')
      };
    }
    if (/no space|disk full|мало місця|бракує місця|\b507\b/.test(low)) {
      return {
        code: 'FR-DISK-LOW',
        title: 'Бракує місця на диску',
        message: 'Для завершення бракує місця на диску. Уже завантажене збережено',
        saved: 'Чернетка й завантажені частини не видалялися.',
        actionLabel: 'Перевірити знову',
        run: () => FW.openSystemTab('storage', 'disk')
      };
    }
    if (/moov atom|invalid data|unreadable|кліп не відкривається/.test(low)) {
      return {
        code: 'FR-CLIP-READ',
        title: 'Кліп не відкривається',
        message: 'Цей кліп не відкривається. Інші кліпи залишилися',
        saved: 'Ваш текст і решта доданих кліпів збережено.',
        actionLabel: 'Замінити кліп',
        run: () => FW.go('videos/start')
      };
    }
    if (/needs_login|session expired|relogin|сеанс|сесія/.test(low)) {
      return {
        code: 'FR-SESSION-EXPIRED',
        title: 'Сеанс каналу закінчився',
        message: 'Увійдіть у вибраний канал знову. Чернетка чекає',
        saved: 'Готове відео й текст збережено. Нічого не відправлено.',
        actionLabel: 'Відновити доступ',
        run: () => FW.openSystemTab('integrations', 'meta:instagram')
      };
    }
    if (/verify_if_published|lost response|відповідь загубилася|невідомий результат/.test(low)) {
      return {
        code: 'FR-EXT-UNKNOWN',
        title: 'Потрібна звірка результату',
        message: 'Сервіс міг прийняти запит. Повторну відправку призупинено',
        saved: 'Повтор заблоковано, щоб уникнути дубля чи повторної оплати.',
        externalNote: 'Зупинка локальної роботи не скасовує запит, який уже прийняла зовнішня сторона.',
        blockRetry: true,
        actionLabel: 'Звірити результат',
        run: () => FW.openSystemTab('support')
      };
    }
    return {
      code: 'FR-GENERIC',
      title: 'Роботу зупинено',
      message: FW.errorText(s),
      saved: 'Готові частини роботи збережено.',
      actionLabel: 'Підтримка',
      run: () => FW.openSystemTab('support')
    };
  };

  FW.uxErrorCard = (raw, { language = 'uk-UA', title = '', onRetry = null, extraActions = [] } = {}) => {
    const info = FW.uxError(raw, language);
    if (title && info.code === 'FR-GENERIC') info.title = title; // a failure is not a pause the person asked for
    return box('ux-err-box',
      box('row', icon('alert', 18), el('strong', {}, info.title)),
      el('p', {}, info.message),
      info.saved && small(info.saved),
      info.externalNote && el('small', { class: 'ux-err-ext' }, info.externalNote),
      el('small', { class: 'ux-err-code' }, 'Код підтримки: ' + info.code),
      box('row',
        !info.blockRetry && onRetry && btn('Повторити', onRetry, 'refresh', 'small primary'),
        info.actionLabel && btn(info.actionLabel, info.run, null, 'small'),
        ...extraActions.filter(Boolean)));
  };
})();
