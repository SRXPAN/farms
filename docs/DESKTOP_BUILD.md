# Настільний застосунок Frankenstein

Оболонка Tauri (`desktop/`) запускає ядро `factory.exe ui` у фоні без консолі й показує Workbench у нативному вікні з іконкою в треї. Логіка ферми та сам Workbench лишаються в Go-ядрі.

## Вимоги

- Rust stable з toolchain MSVC через [rustup](https://rustup.rs): `rustup default stable-x86_64-pc-windows-msvc`.
- Tauri CLI: `cargo install tauri-cli --version "^2" --locked`.
- Visual Studio Build Tools: робоче навантаження «Desktop development with C++» (MSVC) і Windows 10/11 SDK.
- WebView2 Runtime (є в оновленій Windows 10/11; інсталятор сам довантажить його за відсутності).
- Go 1.23+ для ядра. NSIS Tauri завантажує сам під час першої збірки, тоді потрібна мережа.
- Скрипт збірки сам додає `%USERPROFILE%\.cargo\bin` до `PATH`.

## Запуск для розробки

З кореня репозиторію в PowerShell:

```powershell
if (-not (Test-Path bin\factory.exe)) { powershell -ExecutionPolicy Bypass -File scripts\build_desktop.ps1 -StageOnly }; cd desktop\src-tauri; cargo tauri dev
```

Перша частина збирає ядро з локальними кешами `.cache\`, лише якщо `bin\factory.exe` ще немає. Замість `cargo tauri dev` можна `cargo run`. Застосунок лежить у `desktop\src-tauri\target\debug\`, найближчий предок із `config\` і `bin\factory.exe` — корінь репозиторію, тому вікно працює з робочою фермою: `data\`, `.env`, адаптери, моделі. Після змін коду натисніть у програмі «Оновити програму» (розділ нижче) або перезберіть `bin\factory.exe` і виберіть у треї «Перезапустити ядро». Щоб не запускати робочу ферму, вкажіть окрему теку з `config\` і `.env`: `$env:FRANKENSTEIN_ROOT = 'D:\farm-test'`. Ядро однаково береться з `bin\` репозиторію.

## Збірка інсталятора

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build_desktop.ps1
```

Скрипт збирає `bin\factory.exe` (`go build -trimpath`) і показує `vcs.revision`/`vcs.modified`. За `vcs.modified=true` він лише попереджає: для релізу збирайте з чистого дерева. Далі ресурси (`factory.exe`, `.env.example`, `config\`) копіюються в `desktop\src-tauri\resources\`, у `target\bundle.override.json` пишеться `bundle.resources` і запускається `cargo tauri build --bundles nsis`. Результат у `dist\desktop\`:

- `Frankenstein-Setup.exe` — інсталятор для поточного користувача без UAC у `%LOCALAPPDATA%\Frankenstein`, ярлик у меню «Пуск» → Frankenstein.
- `Frankenstein.exe` — сам застосунок без ресурсів. Запущений із `dist\desktop\` знаходить корінь репозиторію, тож годиться для швидкої перевірки, а не для іншого ПК.

Ключі: `-SkipGo` бере наявний `bin\factory.exe`, `-StageOnly` зупиняється після підготовки ресурсів, без збірки Rust. Версію застосунку задає `version` у `desktop\src-tauri\tauri.conf.json`, версію ядра показує `factory version`.

## Де лежать дані

Корінь ферми визначається так:

1. Змінна `FRANKENSTEIN_ROOT`, якщо вона задана і вказує на теку.
2. Інакше найближча тека, починаючи з теки `Frankenstein.exe` і вгору, де є `config\` і `factory.exe` або `bin\factory.exe`. У розробці це корінь репозиторію.
3. Інакше тека самого `Frankenstein.exe`.

Встановлена копія використовує як корінь `%LOCALAPPDATA%\Frankenstein`: там з'являються `data\`, `logs\` і `.env`. Якщо `.env` немає, під час першого запуску його створює копія `.env.example`. Видалення програми зберігає `data\` і `.env`. Ядро береться з `<корінь>\bin\factory.exe` (власна збірка ферми), інакше поруч із `Frankenstein.exe`, інакше з `bin\factory.exe` репозиторію, звідки запущено програму. Запускається не сам файл, а його копія в `%LOCALAPPDATA%\com.frankenstein.factory\core\`, тому `bin\factory.exe` не блокується: агенти й скрипти можуть перезбирати його, поки програма працює.

Щоб встановлена програма працювала з наявною фермою, де вже є адаптери з `.venv`, `tools\` і моделі, задайте корінь і перезапустіть застосунок:

```powershell
[Environment]::SetEnvironmentVariable('FRANKENSTEIN_ROOT', 'C:\SRX\farms', 'User')
```

Вивід ядра пишеться в `<корінь>\logs\desktop_backend.log`. Понад 5 МБ файл переходить у `.1`. Журнал самої ферми лишається в `logs\factory.log`.

## Оновлення з програми

Відкрийте «Налаштування й оновлення» з меню трею або кнопкою «Оновити програму» в Workbench («Система» → картка «Збірка», видно лише всередині програми). Сторінка показує запущене ядро, коміт і кількість незакомічених файлів, останній змінений файл після збірки та адаптери з новішими залежностями.

- «Оновити програму»: `go build` у `bin\factory.next.exe` з кешами `.cache\` → перевірка `factory version` → за бажанням `go vet` і `go test ./...` та `uv sync --locked` для адаптерів із новішим `uv.lock` → заміна `bin\factory.exe` і перезапуск ядра. Невдала збірка чи тест нічого не змінює. Якщо нове ядро не відповіло на `/api/health`, програма сама повертає попередню версію.
- «Повернути попередню» міняє місцями поточну й попередню версії ядра (зберігається одна).
- «Зібрати інсталятор» запускає `scripts\build_desktop.ps1 -SkipGo`. Після нього «Встановити оновлення» відкриває `dist\desktop\Frankenstein-Setup.exe`, інсталятор сам закриє програму. Потрібне, лише коли змінився `desktop\`: сторінка показує це окремо.
- Журнал кроків — у `<корінь>\logs\desktop_update.log`. Оновлення доступне, коли корінь ферми або тека програми містить вихідний код (`go.mod`, `cmd\factory`). Для встановленої копії задайте `FRANKENSTEIN_ROOT` на репозиторій.

## Поведінка

- Ядро стартує як `factory.exe ui --root <корінь> --addr 127.0.0.1:<порт> --no-browser` на порту 8080 або першому вільному з 8081–8099. Якщо в цьому діапазоні вже працює Workbench того самого кореня, вікно під'єднується до нього, і «Вийти» закриває лише вікно.
- Хрестик ховає вікно в трей. Меню трею: «Відкрити панель», «Відкрити у браузері», «Відкрити папку даних», «Перезапустити ядро», «Автозапуск із Windows», «Вийти (зупинити ферму)».
- «Вийти» зупиняє ядро через `POST /api/system/shutdown` з одноразовим токеном у змінній середовища. Якщо за ~15 с процес не завершився, все дерево процесів знімає Windows Job Object.
- «Автозапуск із Windows» додає запис Run для поточного користувача. Застосунок стартує з `--minimized` одразу в трей.
- Повторний запуск лише показує вже відкрите вікно. `Frankenstein.exe --quit` просить запущену копію зупинити ферму так само, як «Вийти».
- Посилання на платформи, знімки екрана й інструкції відкриваються в системному браузері, у вікні лишається тільки Workbench.
- Не вмикайте разом цей автозапуск і `scripts\install_autostart.ps1` (завдання «Farm Workbench»): вони стартують ту саму ферму двічі. Залиште щось одне.

## Усунення проблем

- **Порт зайнятий.** Знайдіть власника: `Get-NetTCPConnection -LocalPort 8080 -State Listen | ForEach-Object { Get-Process -Id $_.OwningProcess }`. Якщо зайнято весь діапазон 8080–8099, звільніть порт або зупиніть зайвий екземпляр.
- **Картка помилки з хвостом журналу.** Ядро не стартувало або не відповіло на `GET /api/health`. Повний текст у `<корінь>\logs\desktop_backend.log` (і `.1`) та `logs\factory.log`. Часті причини — інша збірка тримає `data\scheduler.lock` або немає `factory.exe`.
- **Чи зупинилась ферма.** Після «Вийти» `Get-Process factory -ErrorAction SilentlyContinue` має нічого не повернути.
- **`go build` падає з «Access is denied».** `bin\factory.exe` запустив хтось інший (`start_factory.bat`, тести). Сама програма запускає копію ядра й файл не блокує. Зупиніть інший запуск або збирайте з `-SkipGo`.
