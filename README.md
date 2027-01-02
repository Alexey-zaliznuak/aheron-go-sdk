# Aheron Go SDK

## Переход на контакты в v0.92.0

Это несовместимое изменение. Обновляйте SDK вместе с сервисами платформы
и провайдерами интеграций. UUID записей и их принадлежность проектам сохраняются.

| Раньше | Теперь |
| --- | --- |
| `Subject`, `SubjectID`, `IntegrationSubjectID` | `Contact`, `ContactID`, `IntegrationContactID` |
| `SearchSubjects`, `UpsertSubject`, `GetSubject` | `SearchContacts`, `UpsertContact`, `GetContact` |
| `/subjects`, `subjectId`, `subjectIds` | `/contacts`, `contactId`, `contactIds` |
| `subjectevents`, `Manifest.SubjectEvents` | `contactevents`, `Manifest.ContactEvents` |
| `Vars.Subject`, `ScopeSubject` | `Vars.Contact`, `ScopeContact` |
| `ParseV1`, `ParseReferenceV1` | `ParseV2`, `ParseReferenceV2` |

В новых выражениях используйте `{{contact.name}}` и `{{context.contactId}}`.
Парсер V2 читает прежние ссылки `subject.*` и `context.subjectId`.
Для повторной доставки ранее подписанных заданий `integration.ExecutionContext`
читает также `subjectId`, а `integration.ParseVars` принимает `vars.subject`
и старый ключ в `vars.context`. Два написания одного поля в одном объекте
вызывают ошибку. Для новых сообщений используйте только формат контактов.
Проверяйте подпись и идентичность запроса по исходным байтам до декодирования.
Оба префикса `contact` и `subject` зарезервированы. До переключения проверьте
отсутствие конфликта со slug интеграции `contact`. Повторно опубликуйте
манифесты с обновлёнными полями и проверьте сохранённые настройки блоков.

Клиент установки `integration.AgentClient` поддерживает продолжения `agent-wake/1`.
Укажите `AllowWake` и стабильный `ConversationID`, только если храните один
таймер на диалог. При завершении отправьте сообщения и сохраните `Result.Wake`
вместе с ID завершённого запуска. В момент `At` передайте актуальную историю,
`Wake.RequestID` и `Resume{RunID: previous, Trigger: "timer"}`. Если раньше
пришло сообщение, отмените таймер и используйте ID нового запроса с trigger
`message`. Обновляйте очередь атомарно. Начатый запуск нужно завершить до
следующего. Ответ с `Silent` только снимает ожидание, без сообщения и выхода.
При отсутствии `AllowWake` контракт запуска не меняется.

Клиент `Agents` работает с пользовательской авторизацией владельца или администратора
проекта. Он поддерживает подключения Aheron, каталог и настройки моделей, группы,
внешние MCP, общую память, проверочные запуски и общие чаты. Ключи и вход через OAuth
остаются в интерфейсе. При конфликте перечитайте версию. Отправка сообщения и запуск
могут стоить денег и выполнять действия. Для повтора сохраните исходный requestId,
порядок файлов, seq и всё тело. Проверка транспорта — `task test:platform`.

Пакет [`readcache`](readcache/README.md) предоставляет Redis-кеш чтений с локальным
singleflight, распределённой арендой, поколениями инвалидирования и защитой от
запоздавшей записи. Используется сервисами для неизменяемых контрактов и короткого
кеширования конфигурации; не заменяет актуальные проверки прав и состояния.

Общий API-клиент `aheron.New` находится в корне этого же Go-модуля: проекты,
схемы и существующий CRM-клиент с явным выбором user JWT, project key или
integration OAuth. Методы CRM не дублируются. `platform` содержит реализацию
проектов/схем, аналитики и безопасный пользовательский transport; это пакет, не третий SDK.
`Schemes.GetGraph` читает шаги, настройки, ветки и связи сохранённого графа одной
ревизии; `Schemes.GetStep` — полное содержимое отдельного шага с правами пользователя.
[Контракт и примеры](docs/user-api.md).

`Client.NamedTriggers.Activate` запускает именованный триггер, если клиент
создан с `aheron.Config{ProjectAPIKey: ...}`. В
`platform.NamedTriggerActivation` передайте `ActivationKey`, `ContactID` и при
необходимости `Payload` типа `json.RawMessage`. Значение `nil` пропускает поле,
а `json.RawMessage("null")` отправляет JSON null. Метод возвращает идентификаторы
принятых контекстов и не ожидает завершения сценария.

`Client.Analytics` предоставляет каталог папок/счётчиков/аудиторий/разбиений,
версионные дашборды, временные ряды, текущие значения и атомарные команды.
Используется пользовательский JWT и база `BaseURL + /analytics`; внутренние
токены и project API keys не подставляются. Записи не повторяются автоматически.
Точные значения и ревизии остаются десятичными строками. Выдача/обновление пользовательских OAuth
токенов пока не реализованы. Существующий integration.Client совместим.

`integration.Client.Analytics` создаёт и читает обычные определения через
`CreateDefinition` / `GetDefinition`: папки, метрики, аудитории и разбиения.
`AnalyticsOAuth` использует audience `analytics` и отдельные права `analytics.read`
и `analytics.write`, с текущим проектом и установкой. API расположен под
`/api/analytics/clients/projects/{projectId}`; записи не повторяются автоматически.
Повтор создания с тем же ID и содержимым идемпотентен, иное содержимое — конфликт.
Интеграция хранит свои связи с ресурсами у себя и не передаёт их в аналитику.
В SDK 0.65 удалён неиспользуемый контракт источников рассылок и шаблонных привязок.

SDK для построения бэкендов интеграций Aheron на Go. Закрывает **обе** стороны
модели доверия платформы:

- **Входящее** (платформа → интеграция): `Verifier` проверяет Ed25519-подпись
  платформы (по JWKS, выбор ключа по `kid`) и свежесть timestamp. `Handle`
  оборачивает эндпоинт `action_url` (тело проектирует автор — читается через
  `DecodeBody` в свою структуру). `HandleOAuthLifecycle` принимает подписанный
  OAuth lifecycle-контракт, а `HandleVariableValues`
  обслуживает typed contract динамических значений переменных.
- **Исходящее** (интеграция → платформа): `Client` вызывает OAuth-эндпоинты
  платформы для resolve шага, активации/списка триггеров и публикации каталога.
  Явные project API keys остаются способом работы с пользовательскими
  подключениями CRM, Files и Links.

Помимо этого в SDK есть `outbox` — relay транзакционного outbox, не зависящий
ни от какой БД (см. ниже).

Модуль: `github.com/Alexey-zaliznuak/aheron-go-sdk`. Требует Go 1.25+.

Для перехода интеграций на OAuth добавлен пакет `integrationoauth`: получение
токенов через private_key_jwt, общий кеш установок и HTTP-клиент с ограниченным
повтором после 401. [Подключение и границы OAuth](docs/integration-oauth.md).
FilesOAuth разделяет OAuth-запросы media API и presigned S3 PUT;
[конфигурация и жизненный цикл загрузки](docs/integration-oauth.md#files-media-api-и-загрузка-байтов).
`integration.New` поддерживает `ExecutionOAuth` для Steps/Triggers,
`CRMOAuth` для CRM-методов, `FilesOAuth` для Files и `LinksOAuth` для проектных
Links-методов. ApplicationOAuth подключает Catalog.Sync и общий
Links.RegisterCallback по application OAuth без project/installation scopes.
Подключение хранилищ и lifecycle receiver выполняются в каждой интеграции.

## Установка

```bash
go get github.com/Alexey-zaliznuak/aheron-go-sdk/integration
```

В репозитории два модуля. Корневой — тот, что нужен любой интеграции. Отдельно
лежит `aheron-go-sdk/ydb` с YDB-спецификой; он вынесен в подмодуль, чтобы
`ydb-go-sdk` вместе с деревом gRPC не попадал в `go.sum` интеграций на
PostgreSQL. Ставится и версионируется независимо, см. [`ydb/README.md`](ydb/README.md).

## Модель доверия

Асимметричная, без общих секретов:

- Платформа подписывает исходящие запросы своим приватным ключом и шлёт
  `X-Aheron-Timestamp` / `X-Aheron-Signature` / `X-Aheron-Key-Id`. Интеграция
  проверяет их публичным ключом из JWKS
  (`GET {origin}/.well-known/aheron-integration-jwks.json`).
- Интеграция получает OAuth-токен, подписывая `private_key_jwt` своим ключом.
  Ресурсные вызовы передают `Authorization: Bearer …`. Платформа проверяет
  audience, права, проект, lifetime установки и актуальные поколения доступа.
  Подписанные `X-Integration-*` запросы больше не поддерживаются.

## Быстрый старт

Создайте общий OAuth Provider по [инструкции подключения](docs/integration-oauth.md).
Для уже выданной и сохранённой привязки установки создайте клиента:

```go
client, err := integration.New(integration.Config{
    IntegrationID: integrationID,
    ExecutionOAuth: &integration.ExecutionOAuthConfig{
        Provider: provider,
        ProjectID: projectID,
        InstallationID: installationID,
    },
})
```

`projectID` и `installationID` берутся из доверенного хранилища lifecycle.
Минимальный запускаемый пример для одной существующей установки —
[`examples/echo`](examples/echo/main.go). Для нескольких проектов интеграция
хранит OAuth settings вместе с lifecycle watermark и читает актуальную привязку
перед каждым обращением к платформе.

## Конфигурация клиента

`integration.Config`:

| Поле                                                       | Назначение                                                           | Дефолт                       |
| ---------------------------------------------------------- | -------------------------------------------------------------------- | ---------------------------- |
| `IntegrationID`                                            | id интеграции (uuid), проверяется для каталога                    | —                            |
| `APIKey`                                                   | project API key (`ahr_proj_...`) для CRM                             | —                            |
| `ExecutionURL`                                             | база execution-service с префиксом шлюза `/api/execution`; эндпоинты интеграций под `/integrations/...` | `https://aheron.pro/api/execution` |
| `CRMURL`                                                   | база CRM с префиксом шлюза `/api/crm`; вызовы бьют в `/projects/...` | `https://aheron.pro/api/crm` |
| `MediaURL`                                                 | база media-service с префиксом шлюза `/api/media` (файлы проекта)    | `https://aheron.pro/api/media` |
| `CatalogURL`                                               | база backend с префиксом шлюза `/api` (каталог интеграций)           | `https://aheron.pro/api`     |
| `PublicBaseURL`                                            | свой внешний адрес без слеша на конце; относительные пути манифеста резолвятся по нему | —          |
| `Timeout` / `RetryCount` / `RetryWaitMin` / `RetryWaitMax` | транспорт                                                            | 30s / 2 / 0.5s / 5s          |
| `Logger`                                                   | реализация `integration.Logger`                                      | no-op                        |

Ретраятся только идемпотентные вызовы (GET, а также resolve/активация) на сетевых
ошибках и 502/503/504. Для resolve/reactivate, который вызывающий код может
повторить после потери ответа, передавайте стабильный durable-ключ через методы
`ResolveWithOptions` / `ReactivateWithOptions` и
`integration.ResolveOptions{IdempotencyKey: ...}`. Тот же ключ с тем же запросом
вернёт сохранённый accepted outcome, а с другим запросом — HTTP 409. Старые
`Resolve` / `Reactivate` остаются совместимыми и не посылают ключ. В текущем
keyed-протоколе `variables` должны быть `nil`/пустыми, а ключ — не длиннее 256
байт: SDK проверяет это до HTTP-запроса, потому что внешнюю запись CRM нельзя
атомарно объединить с YDB receipt.

## Возможности

**Исходящее** (`Client`, подписано ключом интеграции):

- `client.Steps.Resolve(ctx, execCtx, output, vars)` — резолв припаркованного
  `integrationAction`. `execCtx` (`integration.ExecutionContext`: `ID`, `Version`,
  `InputKey`, `StepID`) берётся из тела action-запроса (плейсхолдер `{{context}}`);
  вызов уходит на `ExecutionURL` + путь resolve.
- `client.Steps.Reactivate(ctx, execCtx, output, vars)` — повторная активация:
  направляет контакт через выход шага, даже если контекст давно ушёл дальше
  («нажал старую кнопку ещё раз»). Корреляции по версии нет — платформа
  проверяет только владение шагом (`execCtx.StepID` обязателен) и перезаписывает
  позицию контакта на ветке выхода, как активация триггера. Сохраняйте `StepID`
  вместе с `ID`, если интеграция поддерживает поздние активации.
- `client.Steps.ResolveWithOptions(...)` и `ReactivateWithOptions(...)` — те же
  операции с опциональным `idempotencyKey`. Ключ берите из долговечной identity
  действия/задачи и переиспользуйте на каждом retry; не генерируйте новый ключ
  на попытку. Для keyed-вызова передавайте `nil`/пустые `vars`.
- Подписанный контекст действия может содержать `trafficClass` (`bulk` или
  `interactive`) и `executionRunId` (идентификатор запуска, который меняется
  при новой активации переиспользуемого контекста). Сохраняйте класс вместе
  с автоматическими событиями и повторами. Через `ResolveOptions.TrafficClass`
  используйте сохранённый класс для автоматического продолжения или
  `integration.TrafficClassInteractive` для подтверждённого действия
  пользователя. Пустая опция сохраняет серверное наследование. При повторе
  keyed-запроса переиспользуйте прежний ключ и первоначальный запрос, включая
  наличие и значение `trafficClass`. Поле доступно и в вызовах с переменными
  без ключа. Для маршрутизации нужен совместимый релиз execution-service.
- `client.Triggers.Activate(ctx, params)` — активация триггера по внутреннему
  `ContactID` **или** по внешней идентичности (`IntegrationContactID` [+ `Type`]).
- `client.Triggers.List(ctx, projectID, blockKey)` — список инстансов триггера.
  Каждый `TriggerInstance` несёт `Settings` — сырой JSON настроек шага, как их
  сохранил редактор блока. По нему интеграция может построить собственный реестр
  правил (например, паттерны матчинга входящих сообщений) без отдельного канала
  синхронизации.
- `client.Triggers.ListTriggers(ctx, projectID, blockKey)` — то же, но
  возвращает `TriggerListing{ConfigVersion, Triggers}`: помимо инстансов отдаёт
  `configVersion` — счётчик конфигурации триггеров для пары (проект, интеграция),
  которым нужно защищать локальный снапшот правил (см. ниже про `trigger_sync`).
  `List` — обёртка над `ListTriggers`, отбрасывающая версию (`0`, если платформа
  старая и версию не присылает).

**Каталог** (`client.Catalog`, подписано ключом интеграции):

- `client.Catalog.Sync(ctx, manifest)` — публикация собственной декларации:
  блоки и URL-контракт версии. Подробнее — раздел «Манифест каталога».
- `client.Catalog.StartSync(ctx, manifest)` — то же на старте сервиса: джиттер,
  ретраи, результат в лог, ошибку наружу не отдаёт. Зовите горутиной.

**Данные** (`client.CRM`, по project API key):

- `UpsertContact`, `GetContact`, `ListContactVariables`, `SetContactVariables`.
- `AppendContactEvent(ctx, projectID, contactID, params)` добавляет запись в историю контакта через OAuth установки или ключ проекта с правом `crm.write`. Передайте заголовок и стабильный `IdempotencyKey` исходного действия. Повтор с тем же содержимым от того же автора вернёт исходную запись. Изменение содержимого под тем же ключом повтора вернёт HTTP 409. У каждого API-ключа своё пространство повторов. Поля `Type`, `Details`, `Payload` (JSON-объект), `OccurredAt`, `Icon` и `IconURL` необязательны.
- `ListContactEventIcons(ctx)` возвращает открытый словарь адресов по именам `contactevents.Icon` без отправки токена. Предварительно запрашивать его для записи не нужно.
- `ListContactEvents(ctx, projectID, contactID, params)` читает записи всех источников по праву `crm.read`, начиная с последних. Для продолжения передайте `NextCursor` в `ListContactEventsParams.Cursor`. Пустой курсор завершает обход. Поле `Source` указывает на интеграцию (`integration`), ключ проекта (`project`) или ядро (`platform`). Только у интеграции заполнен `IntegrationID`.
- `SearchContacts(ctx, projectID, request)` — фильтр по группам тегов и значениям
  переменных с единой keyset-пагинацией. Это читающий POST: для OAuth нужен
  `crm.read`; тот же метод доступен с user JWT и project API key.
- `CreateVariableDefinition`, `EnsureVariableDefinition` — объявление переменных
  контактов проекта. `Ensure` идемпотентен (конфликт `409` = «уже есть»), поэтому его удобно
  звать один раз на install/старт, чтобы гарантировать переменную перед созданием
  или обновлением контактов по её ключу.
- `ListVariableDefinitions(ctx, projectID, params)` — список определений
  переменных контактов проекта (опционально фильтр `OwnerType`/`IntegrationID`).
  Удобен, чтобы в настройках блока предлагать выбор существующей переменной
  (например «сохранить ответ в переменную X») вместо свободного ввода ключа.
- `client.CRM.WithAPIKey(projectKey)` — дешёвая копия клиента с другим project API
  key поверх общего транспорта. Нужна, когда один процесс интеграции работает от
  имени многих проектов (у каждого свой ключ, выданный на install): держите один
  для явных пользовательских подключений можно создавать копию `WithAPIKey(...)`; установки интеграций используют `CRMOAuth`.

Ветвление по ответу CRM: `integration.IsUnauthorized(err)` (401/403) и
`integration.StatusCode(err)` (точный статус `*APIError`, напр. `409`).

```go
page, err := client.CRM.SearchContacts(ctx, projectID, integration.SearchContactsRequest{
	Filter: &integration.ContactFilter{
		Tags: &integration.ContactTagsFilter{Groups: []integration.ContactTagConditionGroup{
			{Conditions: []integration.ContactTagCondition{
				{TagID: vipTagID, Op: "has"},
				{TagID: archivedTagID, Op: "notHas"},
			}},
		}},
		Variables: []integration.ContactVariableCondition{
			{DefinitionID: tierDefinitionID, Op: "eq", Value: json.RawMessage(`"gold"`)},
		},
	},
	Mode: "matched",
	Limit: 50,
})
if err != nil {
	return err
}
// Для следующей страницы передайте *page.NextCursor в Cursor того же запроса.
// nil означает конец; после полной страницы следующая может оказаться пустой.
_ = page
```

Условия внутри группы тегов объединяются через И, группы — через ИЛИ;
условия переменных объединяются через И с результатом тегов. `nil` в `Filter`
означает отсутствие фильтра. `Mode: "all"` возвращает всех с признаком `Matched`.
`Search` ищет по префиксу имени без учёта регистра. `contains` у переменной
проверяет элемент массива; поиска подстроки в значении переменной нет.
`Value` — `json.RawMessage`: `null`, `false` и `0` передаются без потери значения;
для `exists`/`notExists` значение не требуется.

**Файлы** (`client.Files`, по project API key, платформенный media-service):

- `Upload(ctx, fileName, mimeType, content)` — сохранить файл в пользовательскую
  медиатеку (`library`) и получить `File` (в т.ч. `Namespace` и `URL` — стабильную
  публичную ссылку). Байты **не идут через media-service**:
  SDK сам получает presigned-ссылку, PUT'ит контент напрямую в объектное хранилище
  (с `Content-MD5` для целостности), затем финализирует; хэш контента сервис берёт
  из S3 ETag. Дедуп по содержимому в пределах неймспейса проекта.
- `UploadToNamespace(ctx, namespace, fileName, mimeType, content)` — то же, но в
  явный неймспейс: интеграция кладёт машинно-управляемые файлы (например, вложения
  диалогов) в собственный слаг, чтобы они не попадали в медиатеку пользователя и не
  могли быть оттуда удалены.
- `Replace(ctx, fileID, mimeType, content)` — заменить содержимое файла, сохранив его id
  (и его неймспейс).
- `List(ctx, ListParams{Namespace, Before, Limit})` (пустой `Namespace` — все
  неймспейсы), `Get(ctx, fileID)`, `Rename(ctx, fileID, name)`,
  `Delete(ctx, fileID)` (soft-delete), `Usage(ctx)` — хранимый объём проекта
  (итог + разбивка по неймспейсам).
- `PurgeNamespace(ctx, namespace, lastUsedBefore)` — bulk-очистка своего неймспейса:
  мягко удаляет файлы, не использовавшиеся с указанного момента (`nil` — все),
  возвращает число удалённых. Так интеграция сама ограничивает рост своего хранилища.
- `client.Files.WithAPIKey(projectKey)` — как и у CRM, дешёвая копия под другой
  project API key (мульти-проектный процесс).

**Входящее** (`Verifier`):

- `verifier.Verify(next)` — middleware `net/http`: проверка подписи + timestamp.
- `verifier.Handle(fn)` — хендлер `action_url`: проверка подписи + вызов `fn(ctx, r)`;
  тело читается через `integration.DecodeBody(r, &dst)`.
- `verifier.HandleOAuthLifecycle(integrationID, fn)` — отдельный lifecycle-хендлер
  для OAuth installation settings и упорядоченных install/uninstall событий.
- `verifier.HandleTriggerSync(fn)` — хендлер `trigger_sync_url`: проверка + декод
  `TriggerSyncRequest{ProjectID, BlockKey, ConfigVersion}` + вызов `fn`
  (пересинхронизируйте локальные правила по версии).
- `verifier.HandleVariableValues(fn)` — typed endpoint динамических значений:
  проверка подписи, декод и валидация `VariableValuesRequest`, вызов `fn`, затем
  валидация и JSON-кодирование `VariableValuesResponse`.
- `integration.DecodeBody(r, &dst)` / `integration.VerifiedBody(r)` — доступ к проверенному телу.
- `integration.ParseVars(raw)` — разбор плейсхолдера `{{vars}}` из тела
  action-запроса (см. ниже).

`JWKSURL` в `VerifierConfig` можно не задавать — пустое значение подставит
`DefaultJWKSURL` (`https://aheron.pro/.well-known/aheron-integration-jwks.json`).
Задавайте его только для нестандартного деплоя платформы.

### Переменные в настройках блока (`{{vars}}`)

Общий пакет `variables` реализует `aheronVarsV2` для исполнения и переноса схем.
`integration.Vars` использует тот же parser и resolver. `ParseVars`, `Substitute`
и `SubstituteFunc` возвращают ошибки: потребитель должен обработать их до внешнего
действия блока. Это изменение API и смысла bare keys по сравнению с прежним SDK.

```json
{
  "projectId": "target-project",
  "project": { "course": "Go" },
  "contact": { "name": "Иван" },
  "integrations": { "payments": { "payment_url": "https://example.test/pay" } }
}
```

- `{{foo}}` и `{{contact.foo}}` читают только пользовательскую contact variable.
- `{{project.foo}}` читает project variable. `{{project.id}}` — системный ID из
  `projectId` конверта, а не значение переменной с ключом `id`.
- `{{payments.foo}}` читает definition интеграции payments. Установка/удаление
  интеграции не меняет интерпретацию: нет fallback к объекту contact или project.
- `{{contact.order.items.0.title}}` читает поле объекта/элемент массива. `order.items`
  без `contact.` означает integration slug `order`, а не contact object.
- `context.*` и `integrationState.*` зарезервированы для runtime; платформа
  передаёт их только в соответствующем контексте. Эти ссылки не являются definitions.
- Корень адресуется key либо ID, если владелец загрузил ID как alias. Parser сам
  не ищет definitions. Путь состоит из разделённых точкой непустых сегментов
  (буквы, цифры, `_`, `-`); JSON-ключи с пробелами/точками и bracket notation пока
  не поддержаны. Массивы используют индексы `0`, `1`, …, без знака/ведущих нулей.

```go
vars, err := integration.ParseVars(body.Vars)
if err != nil {
    return err // map to the integration's invalid-input error
}
text, err := vars.Substitute("Курс {{project.course}} для {{contact.name}}")
if err != nil {
    return err
}
```

Отсутствующий/null конверт — пустая область. Некорректный или плоский конверт
отклоняется. JSON-числа сохраняются через `json.Number`, включая целые больше
2^53; экспонента раскрывается без float64 и с ограничением размера результата.
Неизвестная ссылка в runtime-тексте даёт пустую строку. Незакрытый или некорректный
placeholder даёт ошибку с позицией, без частично обработанного текста.
`SubstituteFunc(template, escape)` экранирует только значения и ровно один раз.
Подставленное значение не разбирается как новый шаблон.

Для экспорта: `variables.ParseV2(text)` → `Template.Parts()` → разрешение каждой
`Reference` через каталог definitions → общий resourceRef. `Scope`, `Namespace`,
`Key` и `AccessPath` доступны отдельно от runtime-значений. `project.id` и другие
runtime-ссылки сохраняются как runtimeRef. `Template.Rewrite` восстанавливает явные
ссылки после сопоставления; это не мигратор старого синтаксиса и не importer графа.
Для собственного renderer используйте `Template.Render` с `Resolver`; по умолчанию
отсутствующая ссылка — ошибка (`MissingError`), `MissingEmpty` включается явно.
Загрузка CRM, сопоставление definitions, права, математика и HTML остаются у владельцев.

### Динамические значения переменных

Платформа вызывает endpoint интеграции в одном из двух режимов:

- поиск: `query`, `cursor` и `limit` (до 200 результатов);
- resolve: `values` (до 100 сохранённых значений), чтобы получить актуальные
  заголовки и иконки.

Поля поиска и `values` нельзя передавать вместе. `projectId` и `variableKey`
обязательны. Каждый элемент ответа должен содержать непустые `value` и `title`;
`nextCursor` допустим только для поиска.

```go
http.Handle("/variable-values", verifier.HandleVariableValues(
	func(ctx context.Context, req integration.VariableValuesRequest) (integration.VariableValuesResponse, error) {
		if req.Values != nil {
			return resolveStoredValues(ctx, req.ProjectID, req.VariableKey, req.Values)
		}
		return searchValues(ctx, req.ProjectID, req.VariableKey, req.Query, req.Cursor, req.Limit)
	},
))
```

### OAuth lifecycle

Контракт `aheron.installation-lifecycle.v1` доставляет подписанные install/uninstall
события с постоянным sequence и публичными `oauth` settings для install. SDK
проверяет адресата, строгую JSON-схему, подпись и точную квитанцию; receiver должен
атомарно сохранять настройки OAuth вместе с lifecycle watermark.

`DecideLifecycle(current, request)` возвращает `applied`, `duplicate` или
`superseded`, а конфликт одинакового sequence возвращает `ErrLifecycleConflict`.
State сохраняется как tombstone после uninstall, чтобы поздние повторы не меняли
новую установку. `ValidateLifecycleOAuth` сверяет сохранённые settings с digest
исходного install-события.

`verifier.HandleOAuthLifecycle(integrationID, fn)` регистрируется на отдельном
POST URL. Lifecycle подписывается доменным Ed25519-префиксом и использует JWKS
платформы; обычная подпись action-запроса для него не подходит. Платформа отправляет
сообщение через `NewLifecycleSender` и принимает только точную `LifecycleReceipt`.
### Trigger sync

После изменения конфигурации триггер-блоков проекта платформа шлёт `POST` на
`trigger_sync_url`. Это **пинг**, а не сами данные: тело —
`TriggerSyncRequest{ProjectID, BlockKey, ConfigVersion}`. `ConfigVersion` —
счётчик для пары (проект, интеграция), инкрементируемый транзакционно вместе с
изменением. Сравните его с локально сохранённой версией: если пришедшая новее —
подтяните актуальный список через `Triggers.ListTriggers` и атомарно замените
снапшот правил, защитив его той же версией. Так дубли и доставки не по порядку
не откатят конфигурацию назад. `ListTriggers` тоже возвращает `configVersion`,
поэтому TTL-ресинки по таймеру используют ровно тот же guard.

```go
http.Handle("/triggers/sync", verifier.HandleTriggerSync(
	func(ctx context.Context, req integration.TriggerSyncRequest) error {
		if req.ConfigVersion <= localVersion(req.ProjectID, req.BlockKey) {
			return nil // устаревший или повторный пинг — игнорируем
		}
		listing, err := client.Triggers.ListTriggers(ctx, req.ProjectID, req.BlockKey)
		if err != nil {
			return err // 500 → платформа повторит
		}
		// Атомарно заменить снапшот, только если версия действительно новее.
		applyRules(req.ProjectID, req.BlockKey, listing.ConfigVersion, listing.Triggers)
		return nil
	},
))
```

### Console view-token

Iframe консоли (`integrations.console_url`) открывается внутри проекта и не
получает auth-токены платформы. Вместо этого платформа передаёт ему короткоживущий
подписанный view-token (через `postMessage`), а iframe шлёт его на бэкенд
интеграции. `ConsoleVerifier` проверяет EdDSA-подпись токена по тому же JWKS
платформы (переиспользует общий загрузчик ключей) и claims (`iss`/`aud`/`purpose`/
`exp`/`nbf`), после чего можно доверять `ProjectID` и `Permissions`. Платформа
выдаёт `console.read` любому участнику проекта, а `console.write` — только
владельцу и администраторам. Перед console-мутацией проверяйте
`claims.HasPermission(integration.ConsolePermissionWrite)`: сохранённый project
API key интеграции намеренно шире прав человека, открывшего iframe. Любая ошибка оборачивает
`ErrConsoleTokenInvalid` — отвечайте `401`, не раскрывая причину.

```go
consoleV, _ := integration.NewConsoleVerifier(integration.ConsoleVerifierConfig{
	IntegrationID: os.Getenv("INTEGRATION_ID"), // обязателен; JWKSURL пуст → DefaultJWKSURL
})

http.HandleFunc("/console/data", func(w http.ResponseWriter, r *http.Request) {
	claims, err := consoleV.Verify(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !claims.HasPermission(integration.ConsolePermissionWrite) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// claims.ProjectID теперь доверенный — отдать данные консоли по проекту.
	_ = claims
})
```

## Манифест каталога

Интеграция объявляет свои блоки и URL-контракт версии **в коде**, а не руками в
UI платформы, и сама публикует декларацию через `client.Catalog.Sync`. Так
источник правды один: переименованный выход блока или новый блок доезжают до
каталога тем же деплоем, что и код, который их обслуживает.

```go
func Manifest() integration.Manifest {
	return integration.Manifest{
		ConsolePath:        "/console",
		InstallationLifecyclePath: "/installation-lifecycle",
		ActionPath:         "/api/actions",
		TriggerSyncPath:    "/trigger-sync",
		VariableValuesPath: "/variable-values",
		VariableValueSources: map[string]integration.VariableValueSource{
			"spreadsheetId": integration.RemoteVariableValues(),
		},
		Blocks: []integration.Block{
			{
				Key:     "create-row",
				Kind:    integration.KindAction,
				Name:    "Создать строку",
				Outputs: []string{"created", "failed"},
			},
		},
	}
}
```

Эндпоинты задаются **путями, а не URL**: адрес деплоя приезжает из
`Config.PublicBaseURL`, поэтому один и тот же манифест работает в dev и в проде.
Абсолютный `http(s)`-путь тоже принимается — для вебхука, живущего на другом
хосте. `IframePath` блока пустой означает `/blocks/<Key>` — соглашение, которому
следуют все интеграции, так что обычно его не задают.

`Manifest.BlockKeys()` отдаёт объявленные ключи в порядке декларации: по нему
удобно регистрировать iframe-страницы, чтобы роутер и каталог строились из одного
списка и не могли разъехаться.

### Страницы консоли в боковой панели проекта

`ConsolePages` объявляет разделы консоли, которые платформа показывает в боковой
панели проекта. Это сокращает ежедневный путь: без них до раздела вроде диалогов
надо зайти в проект, в список интеграций, в интеграцию, в консоль и только там
переключить вкладку.

```go
ConsolePages: []integration.ConsolePage{
	{
		Key:   "dialogs",
		Label: "Диалоги",
		Path:  "/console/dialogs",
		Icon:  mustIcon("assets/icons/dialogs.svg"),
	},
},
```

- `Key` — идентичность пункта: смена ключа заменяет один пункт другим.
- `Path` — страница, которую интеграция уже отдаёт. Открывается она так же, как
  консоль: внутри платформы, в iframe, под коротким console view-token'ом.
- `Icon` необязательна — без неё платформа рисует пункт со своим fallback, так что
  страницу можно объявить сейчас, а картинку добавить позже.

Иконка едет **байтами внутри манифеста**, а не ссылкой на хост интеграции:
платформа кладёт её в свой бакет и оттуда отдаёт браузеру. Боковая панель проекта
не должна ломаться, когда интеграция лежит, а ходить по URL, которым управляет
интеграция, платформа не станет. Читать файл удобно из того же `go:embed`, в
котором лежат web-ассеты:

```go
//go:embed all:assets/dist
var distFS embed.FS

icon, err := integration.IconFromFS(distFS, "assets/dist/icons/dialogs.svg")
```

Ограничения: до 8 страниц, иконка до 32 КиБ, тип `image/svg+xml`, `image/png` или
`image/webp`. Манифест целиком, вместе с иконками, едет одним подписанным запросом,
и платформа ограничивает его тело 1 МиБ.

Иконка перезаливается только когда меняется её содержимое: платформа хранит хеш и
на совпадении не трогает ни бакет, ни запись. Поэтому `Sync` на каждом старте
реплики остаётся дешёвым.

Что происходит на стороне платформы:

- Манифест — **полное желаемое состояние**. Блок, которого в нём нет, из каталога
  удаляется; эндпоинт, который не объявлен, обнуляется. Так же и со страницами
  консоли: пропавшая из декларации страница уходит из боковой панели (согласия,
  как на удаление блока, тут не требуется — на пункт меню не ссылается ни одна
  схема).
- Вызов **идемпотентен**: если манифест совпадает с опубликованной версией,
  платформа не пишет ничего и возвращает `Changed=false`. Поэтому звать `Sync` на
  каждом старте каждой реплики безопасно — реплики, гоняющиеся за публикацией
  одного и того же манифеста, сходятся к одной новой версии.
- Удаление блока требует явного согласия: ключ, который был в опубликованной
  версии и исчез из манифеста, должен быть перечислен в `Retired`, иначе
  платформа откажет. Пропавший блок ломает схемы, которые его уже используют, а
  случайное удаление в коде на проводе выглядит точно так же, как намеренное.
- `Published=false` с непустым `Reason` — платформа подготовила черновик, но
  опубликовать не смогла. Сегодня это только subflow-блок, под-схему которого ещё
  не собрал человек в UI. Это не ошибка: логируйте предупреждение и работайте
  дальше.

Вне манифеста остаются `slug`, имя и описание в каталоге, публичный ключ и само
создание интеграции — это делает человек через UI платформы. `Sync` только
обновляет уже существующую запись.

### Когда отправлять

На старте сервиса, отдельной горутиной:

```go
if cfg.CatalogSyncEnabled {
	go client.Catalog.StartSync(ctx, catalog.Manifest())
}
```

`StartSync` ждёт небольшой джиттер (он разводит реплики, которые в rolling update
стартуют почти одновременно), затем несколько раз пробует `Sync` с backoff и
пишет исход в лог. Ошибку наружу не отдаёт **намеренно**: sync не должен
блокировать старт и readiness — каталог может быть недоступен, а обрабатывать
входящие действия сервис обязан. Худший случай — новые декларации доедут на
следующем старте.

## Транзакционный outbox (`outbox`)

Пакет `aheron-go-sdk/outbox` публикует в брокер строки, записанные в одной
транзакции с изменением, которое они описывают. Он **не зависит от базы**: всё
его касание хранилища — интерфейс из двух методов, поэтому под ним одинаково
работают PostgreSQL и YDB. Тяжёлых зависимостей у пакета нет вовсе.

```go
type Store interface {
    ClaimBuckets(ctx context.Context, owner string, lease time.Duration) ([]int, error)
    PublishBucket(ctx context.Context, bucket int, owner string, limit int,
        publish func(context.Context, Event) error) (published int, err error)
}
```

Очередь шардирована на бакеты, и инстанс публикует только те, на которые держит
аренду. Инстансы делят очередь между собой вместо гонки за отдельные строки —
именно это заменяет `SELECT ... FOR UPDATE SKIP LOCKED` там, где его нет. Один
инстанс просто забирает все бакеты. Бакет, `partition_key` и партиция брокера
связаны одним хешем, поэтому порядок событий одного ключа держится сквозным.

```go
relay := outbox.NewRelayWithOptions(store, outbox.PublisherFunc(
    func(ctx context.Context, ev outbox.Event) error {
        err := writer.WriteMessages(ctx, kafka.Message{
            Topic: topic,
            Key:   []byte(ev.PartitionKey),
            Value: ev.Payload,
        })
        switch {
        case err == nil:
            return nil
        case isSharedBrokerFailure(err):
            // Network, broker/auth outage, 429 and similar dependency-wide
            // failures do not consume this event's poison-message budget.
            return outbox.Transient(err, retryAfter(err))
        case isEventSpecificRejection(err):
            // Retrying the same payload cannot help; unblock the bucket by
            // moving precisely this row to dead letters.
            return outbox.Permanent(err)
        default:
            // Untyped failures retain the Store's bounded retry budget.
            return err
        }
    }),
    outbox.Config{Logger: zaplog.New(log)},
    outbox.WithObserver(metrics),
)
go relay.Run(ctx)
```

После нетерминальной ошибки relay включает для конкретного бакета exponential
full-jitter backoff (по умолчанию от 500 ms до 30 s). Положительный
`RetryAfter` у `outbox.Transient` имеет приоритет. Остальные бакеты продолжают
работать. Это одновременно не даёт недоступному брокеру получать запрос на
каждом 200-ms poll и не превращает общую аварию в сотни poison-событий.

`outbox.Observer` — независимый от Prometheus/OpenTelemetry metrics seam. Он
отдаёт результаты publish без event ID/payload/partition key и bucket backoff;
из него строятся counters по `ErrorClass`, latency histogram и backoff gauges.
Observer вызывается одним bounded async worker: медленный callback не блокирует
publish, переполненная очередь дропает observations, panic изолируется. Счётчики
дропов и panic доступны через `Relay.DroppedObservations()` и
`Relay.ObserverPanics()`. Размер очереди меняется через
`outbox.WithObserverQueue`; backoff — через `outbox.WithRetryBackoff`. Новые
настройки намеренно не добавлены полями в `outbox.Config`, чтобы minor-релиз не
сломал существующие unkeyed literals.

`outbox.WithMaxConcurrentBatches(n)` ограничивает число одновременно работающих
пачек одного relay. После каждой пачки бакет освобождает слот для ожидающих
бакетов. Ожидание слота прерывается при отмене или потере аренды.

Готовый `Store` на YDB — в подмодуле [`ydb`](ydb/README.md) вместе с DDL схемы.
На PostgreSQL два метода пишутся своим SQL: `ClaimBuckets` — условный `UPDATE`
по таблице аренд, `PublishBucket` — чтение головы бакета с удалением строки
после успешной публикации.

Operator-функции вынесены в отдельный optional-интерфейс
`outbox.DeadLetterStore`: keyset-list, точечный get, идемпотентный targeted
replay и snapshot `pending/dead count + oldest timestamp`. Поэтому добавление
этих возможностей не ломает существующие реализации горячего `Store`.

`outbox.BucketOf` обязан оставаться неизменным: бакет входит в первичный ключ, и
смена хеша оставит уже записанные строки в бакетах, которые никто не опрашивает.
На это есть тест с эталонными значениями.

## Логирование

SDK не тянет конкретный логгер: передайте свою реализацию `integration.Logger`
или используйте готовый zap-адаптер `github.com/Alexey-zaliznuak/aheron-go-sdk/integration/zaplog`. По
умолчанию — молчание (no-op). `outbox` пишет в тот же интерфейс
(`outbox.Logger` — псевдоним того же типа).

## Замечания по деплою

- `Resolve`, `Reactivate`, `Activate` и `List` используют `ExecutionURL` — базу с префиксом
  шлюза `/api/execution` (эндпоинты под `{ExecutionURL}/integrations/...`). Если
  ваш деплой отдаёт execution-service по другому адресу — задайте `ExecutionURL`
  соответственно.
- CRM ходит через префикс шлюза `/api/crm`. Если ваш деплой отдаёт CRM по
  другому адресу — задайте `CRMURL` соответственно.
- Файлы (`client.Files`) ходят через префикс шлюза `/api/media`. Если media-service
  отдаётся по другому адресу — задайте `MediaURL` соответственно.

### Default favorite blocks

Set `FavoriteByDefault: true` on an `integration.Block` to append it to members'
personal project favorites when the integration is installed:

```go
integration.Block{Key: "send-message", Kind: integration.KindAction,
    Name: "Send message", FavoriteByDefault: true}
```

The default is false. The platform snapshots flagged keys on installation and seeds
each member once (including future members). User removals/reordering are preserved.
Manifest updates do not change defaults of existing installations; reinstalling takes
a fresh snapshot. The wire property is `favoriteByDefault`.

## Short links and link callbacks
Client.Links provides Create, Get, List, Disable, RegisterCallback, Deliveries and Replay. Config.LinksURL defaults to https://link.aheron.pro/api. IDs always have 16 base62 characters. Create requires a stable Idempotency-Key per outgoing message/action; it is retained for automatic retries. Signed requests bind method, path/query, body and the idempotency key. Gateways must preserve the path.
RegisterCallback declares an HTTPS URL and enabled state for an endpointKey. CreateLinkRequest.Callback optionally carries that key and arbitrary JSON object Data. LinkVerifier (NewLinkVerifier) verifies the separate link-service JWKS and signed event metadata. Its Handle callback receives LinkEvent with ID, Data, EventID and OccurredAt. Atomically deduplicate EventID with the business effect for at least 31 days from OccurredAt. GET events can be generated by previews/bots and do not authenticate a human. Return nil only after durable acceptance; an error requests retry. This SDK change must be released before integrations can consume it.


## Scheme transfer contracts

### Target resource provisioning

`schemetransfer.ProvisionRequest` / `ProvisionResult` define the internal CRM
contract for one native contact definition, project variable or tag. The request
selects `reuse` (ID + expected key/type) or `create` (key/type/name/description,
and an explicitly supplied value for a new project variable). Contact values,
defaults and integration-owned definitions are excluded. Compatible exact-key
resources appearing concurrently may be reused; existing values are never updated.

`transfercrm.New(baseURL, internalToken, httpClient)` creates the platform client.
`ProvisionResource(ctx, projectID, importID, resourceRef, request)` sends a PUT to
`/internal/projects/{projectId}/scheme-imports/{importId}/resources/{resourceRef}`.
The same address and request digest return the stored receipt. Different payloads
conflict. Persist these addresses in the importing service before sending requests.
The receipt contains only ID, kind, key, type and whether this import created it.

The client validates bounded requests and responses, preserves JSON number tokens,
does not follow redirects, and never propagates response bodies or credentials in
errors. Pass a bounded context and a client with timeouts. This client uses the
platform's internal credential; it must not be exposed to integration/browser code.

### Integration preparation and portable bindings

Each transferable integration block declares
`copyRules: {"version":2,"mode":"callback"}`. The integration-level manifest
provides `ResourceSources`, `ResourceValuesPath`, `PrepareCopyPath` and
`ValidateCopySettingsPath`. Paths resolve against `PublicBaseURL` into the pinned
catalog version. A block without copy rules does not support transfer.

`sourceKey` identifies a shared resource source inside the integration; no
`resourceType` is needed. `VariableValueSource` can connect a filter selector to
that source with `SourceKey` and `ValueSemantics: "resource"` together.
`ValidateDeclaration` checks source dependencies, referenced keys, callback
endpoints and constraints schemas.

`prepareCopy` validates the concrete source configuration, makes defaults
explicit and uses `schemetransfer.NewCopyBuilder` to mark resource references,
actual template expressions and fixed output definitions. It returns
`protocolVersion: 2`, prepared `settings`, a private `plan` and `issues`.
Unmarked prepared values are literal. The platform groups dependencies across
the scheme and creates an immutable template with local resources and bindings.
The private plan and original resource values are not published.

See [dynamic copy preparation](docs/copy-callback-v2.md) for the builder contract
and [signed handlers and lookup](docs/copy-callbacks.md) for HTTP wiring.
Both preparation and final `validateCopySettings` are mandatory and read-only.
The integration owns settings semantics, including provider-dependent options;
SDK validation does not grant project access or prove correct field marking.

The `schemetransfer` package embeds JSON Schema in `Schema()`. `Validate` accepts
definition names such as `copyRules`, `resourceSources`, `lookupRequest`,
`validationResult`, `prepareCopyRequest`, `prepareCopyResponse`,
`validateCopySettingsRequest` and `importPlan`. It rejects unknown/duplicate
fields, unsupported versions and oversized/deep documents. Errors contain a
code/path, not values. Schema compilation never loads external URLs or files.
Callback request/response validation also verifies the negotiated version.

An import mapping may use `{"action":"defer"}` for an integration resource,
without `id` or `definition`. The platform leaves its fields empty and stores an
inactive graph with per-step setup requirements. Target-dependent validation can
wait until editing; installed integration contracts and structural checks remain
mandatory. Completing setup validates the current block, allowing optional
attachments to be removed. Activation requires all required setup and validation.
Native definitions and fixed integration-owned outputs cannot be deferred.

Text and list membership are edited after copying in the normal block editor.
`ResourceList(path, "files")` remaps library references; it does not copy bytes.
`File(path, sourceKey, mediaFileID)` adds a private hosted-file marker to a
resource occurrence. A file source declares `FileImport.Namespace`, and the
manifest supplies `ImportCopyFilePath` for signed, idempotent target-library
registration through `HandleImportCopyFile`. The platform-only `transfermedia`
client captures and imports media-service snapshots. See the [file-transfer
contract and rollout](docs/copy-files.md). These SDK APIs require orchestration
in backend and persistent receipts in the integration before user-facing
automatic copying can be enabled.

`transfermedia.Client.RetireSnapshot` installs a permanent snapshot fence and
accepts asynchronous cleanup. Revoke access to the owning revision first and
retain the snapshot ID for retries. Completed target files are unaffected.
Requires media-service's snapshot retirement endpoint and migration 00013.

Private import plans require authorization, revision/digest, expiration and
lifecycle checks in their owning service; schema validation alone grants none.

### Integration callback protocol and native rules

SDK v0.32.0 accepts only integration copy protocol 2. `CopyRules` contains only
`version` and `mode`; prepare responses always contain `protocolVersion` and
`plan`. Protocol 1 requests and static integration declarations are rejected.
Platform-owned native descriptors use the distinct `NativeCopyRules` type and
`ParseNativeCopyRules`; their version is independent of integration callbacks.

For networks without working IPv6 TLS, SDK publication tasks accept
`GIT_NETWORK_FLAGS=--ipv4`, for example `task release:minor GIT_NETWORK_FLAGS=--ipv4`.
Certificate verification remains enabled.

### Lifecycle catalog declaration

`Manifest.InstallationLifecyclePath` resolves to `installationLifecycleUrl` in
catalog self-sync. It declares the dedicated OAuth lifecycle endpoint. Retired
install, uninstall and migration URLs are not emitted in the current snapshot;
historical published revisions remain owned by the platform.
### OAuth installation settings

`LifecycleRequest.oauth` содержит публичные идентификаторы клиента, установки,
версии доступа и принятую policy. Секреты и URL в сообщении отсутствуют. Settings
сохраняются вместе с lifecycle watermark, а `ValidateLifecycleOAuth` сверяет их
с digest исходного install-события при каждом runtime чтении.


### Integration MCP delegation and authoring

`client.Integrations.ListInstallations` lists the actual project installations,
including their status, independently of MCP availability. An empty `ListMCP`
result does not mean the project has no integrations. `ListMCP` discovers only
consented MCP providers for a project;
`MCPConnection` obtains a five-minute delegation, bound to the user, integration
and installation. Keep this response private: it is transport configuration,
never a model/tool result. `integrationmcp.Connect` uses the published HTTPS
endpoint, rejects redirects, bounds responses, and never retries tool calls.
`Call(..., readOnly=true)` verifies the discovered read-only annotation before
sending. A write transport failure must be treated as an uncertain outcome.

Providers declare `Manifest.MCPPath`, verify `integration.MCPClaims` with
`MCPVerifier`, check current installation identity, and enforce read/write
permissions. Console and user tokens are not MCP delegations. The platform
publishes the signing public key through the existing integration JWKS.

`BlockAuthoringRequest` prepares configuration without executing business
operations. For edits supply the authoritative `baseSettings` and `changes`
(RFC 7396): objects merge, null removes, arrays replace. Unchanged unknown
fields survive; providers reject unsupported changes and validate semantics.
`PreparedIntegrationBlock` preserves the pinned version and reports derived
ports and removed output keys. The platform still owns graph persistence,
permissions, connected-edge validation, operation IDs and revision conflicts.

Run `task test:mcp` for these contracts. Backend support is required for the new
`/projects/{id}/integration-mcp` endpoints.

Clients support an explicit `DisableTimeout: true` transport option. It removes only the SDK request timeout; parent context cancellation, token expiry, permission checks and response contracts remain enforced. Existing `Timeout: 0` keeps its previous default. Integration MCP callers can use `ConnectWithOptions` with the same opt-out; `Connect` keeps its 30-second default.

Campaign integrations use `client.Campaigns`, CRM audience helpers and the
`campaign`/`executionevent` event contracts. See [campaign integration contracts](docs/campaigns.md)
for scopes, revisions, attribution and replay boundaries; run `task test:campaigns`.

`integration.AnalyticsClient.GetCampaignStageSummary(ctx, projectID, campaignID)`
uses current installation OAuth `analytics.sources.read` and returns
`platform.AnalyticsCampaignStageSummary{Binding, StageSet, Graph}`. The API resolves
only the campaign's stable binding; no arbitrary graph IDs, ensure, or enrollment.
Stage definitions include archived entries; all counters remain exact decimal
strings. Missing binding stays an explicit API error. Binding experiment/stage-set
IDs support direct links to the platform analytics graph. Requires the additive
source summary endpoint in analytics-service (`analytics-sources/2` unchanged).

`integration.CampaignClient.Catalog` reads the bounded campaign summary catalog
through installation OAuth (`campaigns.read`). Pass CampaignCatalogOptions and
continue with NextCursor even when Items is empty. Filters must remain unchanged
between pages; UUID order is not creation order. Requires the campaign-service
`/campaigns/page` endpoint; no fallback to an unbounded legacy list.

Installation clients can create ordinary stage sets (expectedRevision 0), read stage graphs and audience sizes. Apply records a contact command with the analytics.write grant and stable operationId.

## Declarative billing quotas
Add `Quotas` to the integration's existing `integration.Manifest`; keep its blocks,
endpoints and other declarations. For example, a package of 1,000 operations for
250 RUB:

```go
priceMinor := int64(25000) // 250 RUB in kopecks, for the whole package.
manifest.Quotas = []integration.Quota{{
    SystemName:         "operations",
    Name:               "Операции интеграции",
    UnitName:           "Операций",
    BillingStep:        1000,
    PurchasePriceMinor: &priceMinor,
}}
result, err := client.Catalog.Sync(ctx, manifest)
```

The existing `Catalog.StartSync` startup path also publishes these declarations.
Do not sync a separate quota-only manifest: omitted blocks/endpoints have the
normal removal semantics. Quotas are the exception: omitted quotas are retained.

`Catalog.Sync` sends declarations over existing application OAuth. No billing
secrets belong in integrations. The gateway assigns the authenticated integration
as owner; billing creates `kind=integration` quotas, with read-only metadata in the admin panel
and available for inclusion in plans. Names are unique within that owner and must
match `[a-z][a-z0-9.-]{0,99}`. Name and unit label are required (up to 200 characters).
Declare at most 500 quotas per manifest. The purchase step is a positive integer;
it does not determine consumption precision (quantities support 0.000001).

Registration is idempotent and independent of block versions: `Changed=false`
does not mean the quota declarations were skipped. Catalog publication and billing
registration use separate transactions. Retry the identical manifest after a
failure or unknown result; an already published block version is safe to retry.
This catalog-only capability does not charge projects.

`client.Catalog.Quota(ctx, id)` and `client.Catalog.QuotaByName(ctx, systemName)`
read this integration's quota through application OAuth. Send the returned ID
in a later declaration to rename it without changing its identity. Old names
stop resolving; a declaration with a new name and no ID creates another quota.
Price nil means unconfigured, zero means free; all prices are RUB with no currency
field. Metadata/price edits never rescale quantities or initiate purchases.

Administrators may delete either quota kind with all plan allocations. Remove a
deleted integration quota from its manifest too, or the next sync recreates it
without restoring allocations.

## User billing catalog
The common facade exposes client.Billing.Plans(ctx) and
client.Billing.Quotas(ctx, integrationID). An empty integrationID selects system
quotas; a UUID selects that integration. Both use the current user access token
against GET /api/billing/plans and GET /api/billing/quotas. Plans exclude hidden
entries. All money is integer RUB kopecks; includedUnits is an exact decimal string
with up to six fractional digits. These methods do not read balances, usage or
subscriptions and offer no mutations.

Quota description is optional plain text (up to 2000 characters). Omitted/empty clears it; legacy rows read as empty. Integration descriptions are updated by declaration only; admin can view them. Roll out billing migration 00010/runtime and backend before integrations using description.

### Project billing
Billing.Accounts/Project read the user's accounts or authorized project subscription;
these reads can initialize a missing primary account/free subscription. CreateAccount
requires a random UUID v4 and starts at zero balance. UpdateAccount renames/pauses an
own account; no client balance adjustment or top-up method exists. AttachAccount
requires project management and ownership of the payer, preserving the paid period.
ChangePlan charges a full new 30-day period immediately; pass a stable operationId
and revision, retry the identical body only. Project quotas use exact decimal strings;
purchased reserves survive resets. Public user access JWT only. Requires enabled
project billing (migration 22 plus auth/backend directories); catalog-only deployments
return 404 for these new routes. No assistant financial tools are added by this SDK.
# Проверка ключа проекта

`projectkey.NewVerifier` подключается к внутреннему auth-service с отдельным
`PROJECT_KEY_LOOKUP_TOKEN`. `Verify` возвращает UUID проекта для действующего
ключа и проверяет актуальность ключа при каждом вызове. Проверка скоупов
остаётся ответственностью API, который принимает ключ.

### Contact event presentation

Declare public metadata in `integration.Manifest.ContactEvents` with `contactevents.Definitions`. Types are scoped to the author. Pass the same stable `Type` in `integration.AppendContactEventParams`. Omit the declaration to preserve it or publish an explicit empty slice to clear. The catalog application client reads up to 50 distinct authors via `Catalog.GetContactEventDefinitions`. A type is optional. Keep previous definitions while their events remain visible. Never include secrets or tracking parameters in icon URLs.

### Custom events without a manifest

Use the `integration` and `contactevents` packages from this module. The client can write a history entry using a project API key with `crm.write`.

```go
client, err := integration.New(integration.Config{APIKey: projectKey})
if err != nil {
    return err
}
event, err := client.CRM.AppendContactEvent(ctx, projectID, contactID, integration.AppendContactEventParams{
    Title: "Начислены бонусы", Details: "500 баллов",
    IdempotencyKey: "bonus:order-123", Icon: contactevents.IconMoney,
})
```

Choose `IconInfo`, `IconWarn`, `IconError`, `IconSettings` or `IconMoney` from `contactevents`. Alternatively, set only `IconURL` to an HTTPS image URL (up to 1024 bytes, no credentials or fragment). The browser loads this image directly. Both inputs together are invalid. When omitted, project writes use `info` and installation writes use their declared presentation. A built-in icon returns both its name and its resolved URL. Replay the original input on a timeout.

### Integration quota usage

After catalog sync resolve owned quota IDs with `Catalog.QuotaByName`. Use one
`Catalog.NewQuotaMeter()` per process. Pass the platform project UUID and current
installation UUID in `integration.QuotaScope`. Call `Blocked(ctx, scope, quotaID)`
before work that requires suspension and decide explicitly how to handle outages.
Call `Add(scope, quotaID, units)` only for billable work. Units are positive integers.
Counters are grouped by installation, quota and second. `Run(ctx, onError)` sends
every ten seconds using catalog application OAuth. Stop producers, join Run, then
call `Flush` with a separate bounded shutdown context. The buffer is volatile
(65,536 samples). Handle Add and Flush errors. Transient retries reuse batch IDs.
A rejected scope or invalid payload (400/403/404/409) is discarded and reported.
Availability is cached for five seconds. The gateway must support both
POST /api/integrations/self/quotas/usage and /api/integrations/self/quotas/availability.

## Storage occupancy

Use `CatalogClient.ReportStorageUsage` for a trusted installation with an
immutable UTC hour and shard. Its receipt uses the same OAuth usage route.
The billing service authorizes storage producers separately. Send decimal
byte-seconds, Unix seconds aligned to the hour and shard 0–63. Retry the
identical window until acknowledged. Do not mix it with event counters.

CRM.EnsureContactIdentities sends 1–128 distinct keys in one project and namespace.
Existing contacts keep their names. The oldest match wins. Optional array union and
prefix + contact ID writes share the transaction. Retry the identical batch after
unknown outcomes. Requires CRM ensure-identities v1, crm.write and variables.write.
