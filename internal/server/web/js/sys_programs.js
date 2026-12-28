'use strict';
// The programs and the hardware of this computer in plain words: what each is for, who needs it, where to get it and
// how to repair it. sys.details shows this above the fields.
(() => {
  const { el, box, btn, icon, small, data: D, sys } = FW;
  // level: extra — only for those who need it, trial — may refuse to work and always has a replacement
  const LEVELS = { extra: 'За потреби', trial: 'Експериментально' };
  const PROGRAMS = {
    adb: { level: 'extra', gives: 'Зв’язок програми з телефонами через USB.', need: 'Лише якщо публікуєте з телефонів Android. Сама публікація з телефону експериментальна: її вмикають у файлі налаштувань після калібрування.', pay: 'Безкоштовно. Умови Google приймаєте ви під час завантаження.',
      key: ['https://developer.android.com/tools/releases/platform-tools', 'Завантажити Platform-Tools'],
      how: 'Завантажте архів для Windows, розпакуйте його повністю. На телефоні увімкніть «USB debugging» і підтвердьте цей комп’ютер.',
      off: 'Щоб забрати доступ комп’ютера, на телефоні в параметрах розробника натисніть «Revoke USB debugging authorizations».' },
    scrcpy: { level: 'extra', gives: 'Екран телефона у вікні на комп’ютері.', need: 'Лише для налаштування телефонів. Публікація працює й без нього.', pay: 'Безкоштовно.',
      key: ['https://github.com/Genymobile/scrcpy/releases/latest', 'Завантажити scrcpy'], how: 'Завантажте архів «win64» і розпакуйте його повністю: файли поруч із програмою теж потрібні.' },
    singbox: { level: 'extra', gives: 'Телефон виходить в інтернет через призначений йому проксі.', need: 'Лише якщо у телефонів є свої проксі.', pay: 'Безкоштовно. За проксі платите ви.',
      key: ['https://github.com/SagerNet/sing-box/releases/latest', 'Завантажити sing-box'], how: 'Завантажте архів «windows-amd64» і розпакуйте його. Програма сама створює налаштування й закриває доступ до них.' },
    'whisper:vulkan': { level: 'trial', gives: 'Розпізнавання мови на відеокарті замість процесора.', need: 'Не потрібне. Звичайний рушій встановлено, і він замінить цей, якщо відеокарта відмовить.', pay: 'Безкоштовно.',
      key: ['https://github.com/ggml-org/whisper.cpp', 'Сторінка whisper.cpp'], how: 'Готової збірки з Vulkan для Windows автори не публікують, тому це варіант для тих, хто збирає програми сам. Потрібні whisper-cli.exe і модель ggml-small.bin.' },
    gpu: { gives: 'Монтаж і розпізнавання мови швидші на відеокарті.', need: 'Залиште «Автоматично»: програма перевіряє відеокарту сама. «Процесор» допоможе, якщо відео виходить із дефектами або драйвер зависає.' },
    disk: { gives: 'Програма зупиняє нову роботу, поки диск не заповнився зовсім, і прибирає вже опубліковані відео з папки відправлення.', need: 'Стандартно 15 ГБ і 7 днів. Неопубліковані відео лишаються.' }
  };
  const label = name => LEVELS[PROGRAMS[name]?.level] || '';

  // An installed copy repairs its own parts itself, after a check of every file.
  const INSTALLED = /^(ffmpeg|ffprobe|yt-dlp|ctranslate2|uv$|tts:|fonts)/;
  function repair(name, state) {
    if (!['WARN', 'FAIL'].includes(state.status)) return null;
    if (INSTALLED.test(name) && D.setup?.managed) {
      return box('stack', FW.callout('Цю частину програма лагодить сама: завантажить її знову й перевірить.', 'warn'),
        box('row', btn('Відкрити «Встановлення»', () => { FW.closeAll(); FW.go('system/setup'); }, 'download', 'small')));
    }
    return PROGRAMS[name]?.key ? FW.callout('Натисніть «Знайти на комп’ютері» або завантажте програму знову з офіційного сайту. Якщо файл заблокував антивірус, не вимикайте захист.', 'warn') : null;
  }
  function about(name) {
    const p = PROGRAMS[name];
    if (!p) return [];
    return [FW.values({ 'Що дає': p.gives, 'Чи потрібно': p.need, 'Хто платить': p.pay }),
      p.how && el('p', {}, p.how), p.key && box('row', el('a', { class: 'btn small', href: p.key[0], target: '_blank', rel: 'noopener noreferrer' }, p.key[1], icon('external', 16))),
      p.off && small(p.off)].filter(Boolean);
  }

  sys.programs = { label, about, repair, has: name => Object.hasOwn(PROGRAMS, name) };
})();
