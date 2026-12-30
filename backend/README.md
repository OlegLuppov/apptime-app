# Backend

Go API регистрации и авторизации с PostgreSQL. Из корня проекта `docker compose up` запускает только PostgreSQL; backend запускается отдельно.

Для общего запуска frontend, backend и PostgreSQL см. [README проекта](../README.md).

## Запуск локально (PowerShell)

В корне проекта:

```powershell
docker compose up -d
docker compose ps
```

Дождитесь состояния `healthy`. PostgreSQL доступен на `localhost:55432`; порт хоста можно изменить переменной `POSTGRES_PORT` при запуске Compose. При первом создании тома PostgreSQL автоматически применяет миграции. Если существующий том ещё не содержит таблиц авторизации, примените миграции вручную из корня проекта:

```powershell
Get-Content -Raw backend/migrations/001_auth.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
Get-Content -Raw backend/migrations/002_avatar.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
Get-Content -Raw backend/migrations/003_monitors.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
Get-Content -Raw backend/migrations/004_monitor_intervals.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
Get-Content -Raw backend/migrations/005_monitor_request_limits.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
Get-Content -Raw backend/migrations/006_monitor_creations.sql | docker compose exec -T postgres psql -v ON_ERROR_STOP=1 -U apptime -d apptime
```

Backend применяет миграции при запуске под блокировкой PostgreSQL и хранит их версии в `schema_migrations`; пользователю базы нужны права владельца таблиц и право создавать таблицы. При первом запуске на существующей базе идемпотентные миграции выполняются повторно. Если миграция не удалась, сервер не запустится и сообщит причину в журнале.

Затем из каталога `backend`:

```powershell
$env:DATABASE_URL = 'postgres://apptime:apptime_dev@localhost:55432/apptime?sslmode=disable'
$jwtSecretBytes = New-Object byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($jwtSecretBytes)
$env:JWT_SECRET = [Convert]::ToBase64String($jwtSecretBytes)
$env:FRONTEND_ORIGIN = 'http://localhost:3000'
go run ./cmd/server
```

`DATABASE_URL` и `JWT_SECRET` обязательны; секрет должен содержать не менее 32 байт. Сохраняйте один и тот же случайный секрет между перезапусками: его смена инвалидирует ранее выданные JWT. `FRONTEND_ORIGIN` — один точный origin без завершающего `/`, по умолчанию `http://localhost:3000`. `SERVER_ADDR` по умолчанию `:8080`. Учётные данные Compose предназначены только для локальной разработки.

Аватары хранятся в `backend/uploads/avatars` (путь относительно рабочего каталога backend); каталог исключён из Git. Путь можно изменить через `AVATAR_DIR`. При замене аватара старые файлы остаются в каталоге.

Универсальные файлы хранятся в `backend/uploads/files`, который также исключён из Git. Путь можно изменить через `FILE_DIR`. Исходный файл и созданный из него аватар хранятся отдельно; неиспользуемые загрузки автоматически не удаляются.

## Мониторинг URL

Backend автоматически опрашивает все точки методом GET, независимо от открытых вкладок. После создания или редактирования первая проверка ставится в очередь сразу; затем используется `interval_seconds`. Конечный HTTP `200` после максимум пяти редиректов означает успех, остальные коды и ошибки DNS/TLS/соединения/таймаута — неуспех. Таймаут проверки — 10 секунд. Доступны только публичные HTTP(S)-сервисы на портах 80/443; внутренние, локальные и зарезервированные адреса блокируются, в том числе после редиректов. Путь и query URL сохраняются при опросе; тела ответов не сохраняются.

Расписание и аренды заданий находятся в PostgreSQL. Несколько экземпляров backend могут работать одновременно. Пул задаётся `MONITOR_WORKERS` (по умолчанию 128, допустимо 1–4096), пул соединений БД ограничен 32 на экземпляр. Если проверка длится дольше интервала, пропущенные запуски не выполняются пачкой. После сбоя аренда освобождается через 30 секунд. Внешний GET может повториться после аварии, но один результат учитывается не более одного раза. Ошибки записи результата и простой backend не создают ложных сбоев сайта.

Миграция `007_monitoring` добавляет состояние, расписание и агрегаты; существующие точки становятся готовыми к проверке. Текущий статус и минутный/часовой счётчики сохраняются атомарно. Минутные данные доступны за 24 часа, часовые — за 30 дней; очистка выполняется при запуске и каждый час пакетами по 1000 строк. Поэтому физическое удаление может отставать от срока хранения на час. При смене URL история точки сохраняется, текущий статус сбрасывается до новой проверки; при удалении точки история удаляется каскадно. Миграция совместима с прежним CRUD; для отката приложения остановите новые обработчики, схема может остаться. Перед применением к рабочей БД подготовьте резервную копию.

`POST /monitors/history` с Bearer-токеном принимает `{"monitor_ids":[1,2],"period":"24h"}`: 1–25 уникальных ID собственных точек, периоды `24h`, `7d`, `30d`. Ответ содержит `from`, `to`, `step_seconds` (300, 3600 или 10800), `items` с точкой, общими счётчиками и `points`. Процент вычисляется по числу успешных проверок, пустые интервалы имеют `percentage: null`. Границы начала периода округлены вниз до разрешения хранения. Запрос использует общий лимит 120 запросов в минуту; чужая или отсутствующая точка возвращает `404`. CRUD-ответы дополнены `version`, `status`, `next_check_at`, `last_checked_at`, `last_http_code`, `last_error`.

Для нагрузочного теста из `backend` задайте `TEST_DATABASE_URL`, `$env:TEST_MONITOR_LOAD = '1'` и выполните `go test ./internal/store -run TestMonitoringLoad -count=1 -v`. Тест использует отдельную временную схему и локальный контролируемый HTTP-сервис, выполняет 1000 проверок с частотой 100 в секунду. Это проверка записи и захвата заданий; реальная пропускная способность зависит от времени ответа сайтов и ресурсов БД.

## Остальные API

`POST /monitors` с заголовком `Authorization: Bearer <access_token>` и JSON `{"url":"https://example.com","interval_seconds":60}` создаёт точку и возвращает её с кодом `201`. URL ограничен 2048 байтами, интервал — целым числом секунд от 1 до 2147483647. На пользователя допускается 100 точек и не более 10 созданий за минуту: при превышении возвращаются соответственно `409` и `429`; удаление не отменяет учёт создания. Запросы создания, получения, изменения и удаления точек вместе ограничены 120 запросами на пользователя в минуту; при превышении возвращается `429`. `POST /monitors/list` возвращает до 25 точек текущего пользователя по убыванию ID; для следующей страницы передайте ID последней точки как параметр `?before=...`. `POST /monitors/{id}/update` принимает те же поля, что и создание, и возвращает изменённую точку с кодом `200`. `POST /monitors/{id}/delete` безвозвратно удаляет точку и возвращает `204`. Оба запроса доступны только владельцу, отсутствующая или чужая точка возвращает `404`. Опрос выполняется автоматически после сохранения точки.

`POST /monitors/favicon` с Bearer-токеном и JSON `{"url":"https://example.com"}` ищет PNG-иконку в HTML страницы или по стандартным путям `/favicon.png` и `/favicon.ico` и возвращает её с кодом `200`; если иконка недоступна, возвращается `204`. Для иконок действует отдельный лимит 240 запросов в минуту на пользователя на каждый сервер. Доступ разрешён только к публичным IP-адресам на портах 80 и 443; локальные и приватные сайты используют иконку по умолчанию. Параметры запроса и фрагмент исходного URL не передаются сайту. Иконки не сохраняются, их получение не влияет на создание или изменение точки.

Все ответы с токенами содержат JSON вида `{"access_token":"...","expires_in":86400}`. JWT действует один день. Refresh-токен действует 30 дней, передаётся только через cookie `refresh_token` с атрибутами `HttpOnly`, `Secure`, `SameSite=None` и путём `/auth/refresh`. При каждом обновлении выдаётся новый refresh-токен, а старый становится недействительным.

Запросы регистрации и входа принимают JSON (`Content-Type: application/json`):

| Запрос | Тело | Успешный ответ |
| --- | --- | --- |
| `POST /auth/register` | `{"email":"alice@example.com","name":"Alice","password":"password1"}` | `201`, JWT и refresh cookie |
| `POST /auth/login` | `{"email":"alice@example.com","password":"password1"}` | `200`, JWT и refresh cookie |
| `POST /auth/refresh` | Без тела; отправить refresh cookie | `200`, новый JWT и refresh cookie |
| `POST /auth/profile` | Заголовок `Authorization: Bearer <JWT>` | `200`, имя, email и `avatar_url` |
| `POST /auth/profile/update` | Заголовок `Authorization: Bearer <JWT>`, JSON `{"name":"Alice"}` | `200`, сохранённый профиль |
| `POST /auth/profile/avatar` | Bearer JWT, multipart-поля `name` и файл `avatar` | `200`, сохранённый профиль |
| `POST /files` | Bearer JWT, multipart-поле `file` | `201`, JSON `{"url":"/files/…","name":"…","size":123}` |
| `GET /files/{owner}/{id}` | Bearer JWT владельца файла | Исходный файл как вложение |
| `POST /auth/profile/avatar/from-file` | Bearer JWT, JSON `{"name":"Alice","file_url":"/files/…"}` | `200`, сохранённый профиль |
| `GET /avatars/{filename}` | Без авторизации | Изображение аватара |
| `POST /auth/refresh/logout` | Без тела; отправить refresh cookie | `204`, сессия отозвана и cookie удалена |

Email нормализуется в нижний регистр и должен быть уникальным; имя обязательно, не более 100 символов; пароль должен занимать от 8 до 72 байт. Ошибки возвращаются в JSON с полем `error`: `400` — некорректные данные, `401` — неверные учётные данные или refresh-токен, `403` — запрещённый origin, `409` — email уже зарегистрирован, `415` — неподдерживаемый тип содержимого, `500` — внутренняя ошибка.

Загрузка принимает PNG или JPEG до 5 МиБ и размером не более 4096 × 4096 пикселей. При превышении размера возвращается `413`. `avatar_url` — относительный путь к публичному изображению; при отсутствии аватара это пустая строка.

`POST /files` принимает файлы любого типа размером до 25 МБ, включая пустые. Исходное имя и размер возвращаются вместе с URL; скачать файл и применить его как аватар может только загрузивший пользователь. Файлы выдаются как вложения с `application/octet-stream`. Для аватаров сохраняются ограничения PNG/JPEG: сначала загрузите файл через `/files`, затем передайте URL в `/auth/profile/avatar/from-file`. Старый multipart-запрос `/auth/profile/avatar` сохранён для совместимости.

Пример в браузере с origin, указанного в `FRONTEND_ORIGIN`:

```javascript
const registration = await fetch('http://localhost:8080/auth/register', {
  method: 'POST',
  credentials: 'include',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'alice@example.com', name: 'Alice', password: 'password1' }),
});
const { access_token } = await registration.json();

const refresh = await fetch('http://localhost:8080/auth/refresh', {
  method: 'POST',
  credentials: 'include',
});
const updated = await refresh.json();
```

Для refresh обязательно передавать заголовок `Origin`, совпадающий с `FRONTEND_ORIGIN`; браузер делает это автоматически. Для production требуется HTTPS. На локальном `localhost` современные браузеры допускают `Secure` cookie по HTTP; используйте одинаковый hostname для frontend и backend. Если frontend и backend находятся на разных сайтах, ограничения браузера на сторонние cookie могут препятствовать авторизации.

## Проверка

Из `backend`:

```powershell
go build ./...
go test ./...
$env:TEST_DATABASE_URL = 'postgres://apptime:apptime_dev@localhost:55432/apptime?sslmode=disable'
go test ./... -count=1
```

Без `TEST_DATABASE_URL` интеграционные тесты пропускаются. Каждый тест создаёт отдельную временную схему, применяет к ней миграцию и удаляет схему после проверки. У указанного пользователя должны быть права на создание схемы.

## Контракт API

Swaggo генерирует контракт Swagger 2.0 (OpenAPI 2.0) в [JSON](docs/swagger.json) и [YAML](docs/swagger.yaml). Аннотации находятся рядом с обработчиками. После изменения API из каталога `backend` выполните:

```powershell
go generate ./cmd/server
npx --yes @redocly/cli@1.34.5 build-docs docs/swagger.yaml --output docs/redoc.html
```

Версия генератора закреплена в `go.mod`; при первом запуске Go скачает его зависимости. Swagger 2.0 описывает access-токен как заголовок `Authorization: Bearer <token>`, а refresh-токен — как заголовок `Cookie`.

Команда Redocly требует Node.js и создаёт [HTML-документацию](docs/redoc.html) со встроенной спецификацией. Для интерактивной работы страницы требуется доступ к CDN Redocly; шрифты загружаются из Google Fonts.
