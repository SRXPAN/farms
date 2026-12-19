// The Workbench text sanitizer: paths and identifiers go, the words around them stay.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const FW = {};
vm.runInNewContext(readFileSync(new URL('../internal/server/web/js/i18n_labels.js', import.meta.url), 'utf8'), { FW, Date, Intl });

const cases = {
  'cpu/int8 режим (локальні моделі в C:\\SRX\\farms\\tools\\models)': 'cpu/int8 режим (локальні моделі)',
  '4 шрифт(ів) у C:\\SRX\\farms\\data\\assets\\fonts (Montserrat.ttf)': '4 шрифт(ів) (Montserrat.ttf)',
  'C:\\Program Files (x86)\\adb\\adb.exe не відповідає': 'локальний файл не відповідає',
  'C:/Users/John Smith/farm/a.mp4: файл зайнятий': 'локальний файл: файл зайнятий',
  'tools\\sing-box\\sing-box.exe [bundled] sing-box version 1.14.9': 'локальний файл sing-box version 1.14.9',
  'multi_scene готово (h264_amf, 8 сцен)': 'Монтаж готово (AMD, 8 сцен)',
  'готово (top_557eaa6668ed, 8 сцен)': 'готово (8 сцен)',
  'Варіант var_a1b2 схвалено': 'Варіант … схвалено',
  'Правило реплікації збережено: rep_0a1b2c3d4e': 'Правило реплікації збережено',
  'C:\\SRX\\farms\\data (доступно для запису)': 'локальна папка (доступно для запису)',
  'потрібні TELEGRAM_BOT_TOKEN та числовий TELEGRAM_CHAT_ID': 'потрібні … та числовий …',
  '529.5 GB вільно (поріг 15 GB)': '529,5 ГБ вільно (поріг 15 ГБ)',
  'співвідношення 16/9, в роботі': 'співвідношення 16/9, в роботі',
};
for (const [raw, want] of Object.entries(cases)) test(raw, () => assert.equal(FW.human(raw), want));
