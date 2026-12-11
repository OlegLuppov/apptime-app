# Frontend

Интерфейс регистрации и входа на Next.js. После авторизации главная страница показывает состояние сессии.

Для общего запуска frontend, backend и PostgreSQL см. [README проекта](../README.md).

## Запуск

Сначала запустите PostgreSQL и backend по [инструкции backend](../backend/README.md), затем из каталога `frontend`:

```powershell
npm.cmd install
npm.cmd run dev
```

Откройте `http://localhost:3000`. По умолчанию frontend обращается к `http://localhost:8080`. Чтобы изменить адрес API, задайте переменную `NEXT_PUBLIC_API_URL` перед запуском или сборкой; значение включается в сборку Next.js. Origin frontend должен совпадать с `FRONTEND_ORIGIN` backend.

Refresh-токен хранится в HttpOnly cookie, а JWT — только в памяти вкладки. После перезагрузки JWT восстанавливается через refresh cookie. Браузер автоматически отправляет cookie; для production требуется HTTPS. На локальном `localhost` современные браузеры принимают Secure cookie по HTTP. Используйте одинаковый hostname для frontend и backend: браузер может блокировать сторонние cookie, если приложения находятся на разных сайтах. Одновременный refresh между вкладками согласуется через Web Locks, если браузер поддерживает этот API.

## Проверка

Для автоматических тестов нужен Node.js 22.14 или новее:

```powershell
npm.cmd run test
npm.cmd run lint
npm.cmd run build
```

Для браузерных тестов запустите frontend отдельно и выполните:

```powershell
npm.cmd run test:browser
```

По умолчанию тесты используют установленный Chrome на Windows. Путь к Chromium-совместимому браузеру можно указать через `BROWSER_EXECUTABLE_PATH`, адрес frontend — через `TEST_FRONTEND_URL`. Тесты используют подставной API. Для дополнительной проверки с локальными backend и PostgreSQL задайте `$env:TEST_LIVE = '1'` и снова запустите `npm.cmd run test:browser`. Эта проверка создаёт и удаляет собственный временный аккаунт через Docker Compose; backend по умолчанию должен быть доступен на `http://localhost:8080`. Если frontend настроен на другой адрес backend, укажите его и в `TEST_API_URL`.
