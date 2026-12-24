# Оценка проекта LibraTrack (Libratrack-RestAPI) и рекомендации

_Дата анализа: 2026-12-01, коммит `f7fd4cb`._

## Статус на 2026-12-22 (изменения после коммита `7b2d590`)

Ниже отчёт описывает состояние на 2026-12-01 (коммит `f7fd4cb`). Ссылки в отчёте ведут на код этого коммита на GitHub. Эта таблица показывает, что сделано после отчёта и когда. Второй анализ всего проекта описан в разделе [Аудит 2026-12-21](#аудит-2026-12-21).

| Раздел отчёта | Статус | Когда | Комментарий |
|---|---|---|---|
| §1. Критичные баги, пп. 1–9 | сделано | 2026-12-02 (`e9366de`); п. 9: 2026-12-10 (`07bd13d`) | Пагинация, фильтр, JSON 404/405, SQL-инъекция, порча данных UI, bio автора, гонка, три проверки theme8, ложь в security-документах. |
| §2. Безопасность | сделано, кроме одного пункта; одно решение изменено | 2026-12-02 (`e9366de`, `5a6bdee`, `16e1f0a`) | Флаг `REQUIRE_AUTH_FOR_WRITES` по умолчанию `true`, а не `false`: проект ведём как продукт. Smoke-тест theme8 явно ставит `false`. Cookie профиля удалена. Вместо неё есть настоящий вход и регистрация в вебе. Не сделано: секрет JWT не передаётся из конфига. Пакет `auth` читает `JWT_SECRET` через `os.Getenv` при каждом вызове ([jwt.go:92](../internal/auth/jwt.go#L92), [jwt.go:118](../internal/auth/jwt.go#L118)), а `config` только проверяет значение. |
| §3. Архитектура, пп. 3.1–3.7 | сделано | 2026-12-02 (`e9366de`, `5a6bdee`) | Отдельный `FlatBookHandler`. `app.go` сократился с ~600 до 256 строк. Репозитории возвращают ошибки. Добавлены пакеты `config` и `apierror`. Swagger встроен через `embed`. Мёртвый код удалён. |
| §4. Производительность | пп. 1–8, 10 сделаны; п. 9 частично | 2026-12-02 (`e9366de`); п. 8: 2026-12-22 (`7b2d590`) | П. 9: `PrepareStmt` не включён ([db.go](../internal/repository/db.go)). П. 8: списки книг и авторов в вебе показывают по 50 строк ([list.go](../internal/handler/web/list.go)), авторов ищет SQL, а не код Go. В строке автора видны первые 10 книг и ссылка на все его книги. На проверочном каталоге из 70 000 книг эти страницы раньше отвечали 500, теперь отвечают быстрее 0,25 с. |
| §5. Миграции | сделано | 2026-12-02 (`e9366de`) | `000004`: статус, цена, триггер, индексы, `NOT NULL`. `000005`: таблица `loans`. Down-миграции удаляют только свои данные. |
| §6. Тесты | сделано | 2026-12-02 – 2026-12-22 | 165 тестов верхнего уровня с `TEST_DATABASE_URL`, 0 SKIP. Есть тесты на Postgres, HTTP API вместе с базой, middleware, роутер, config, вход, регистрацию и лимиты. Покрытие `internal` и `cmd` при общем прогоне: 89,9% (на коммите `6f972ea` тем же способом 78,9%). |
| §7. Репозиторий и DevOps | частично | 2026-12-02 – 2026-12-14 (`e9366de`, `5a6bdee`, `2ff9c00`, `07bd13d`, `aed99ba`) | Сделано: `bin/api` и `.DS_Store` удалены из git, README на английском (задание в [assignment.md](assignment.md)), полный Swagger с проверкой Redocly, `.env.example`, `docker-compose.yml`, `GIN_MODE=release`, multi-stage `Dockerfile` (distroless, не root) и сервис `app`: проект запускается командой `docker compose up --build`. Не сделано: `Makefile`, workflow с `golangci-lint`. Security-документы остались в корне. |

### Новые пункты

Этих пунктов нет в отчёте. Пункты 1–4 найдены при проверке безопасности ([security_audit.md](../security_audit.md)). Пункты 5–16 найдены при повторном анализе 2026-12-14 на коммите `aed99ba`. Пункты 17–23 найдены при аудите 2026-12-21 на коммите `6f972ea`. Пункт 24 найден 2026-12-22 при исправлении живого поиска.

| # | Пункт | Найдено | Статус | Комментарий |
|---|---|---|---|---|
| 1 | API брал роль из токена | 2026-12-10 | сделано 2026-12-14 (`130d7c6`) | `AuthMiddleware` читает аккаунт из БД на каждый запрос. Смена роли и удаление аккаунта действуют сразу. |
| 2 | Нет заголовков безопасности | 2026-12-10 | сделано 2026-12-14 (`130d7c6`) | Строгая `Content-Security-Policy`, `X-Frame-Options`, `nosniff`, `Referrer-Policy`. Встроенный JS удалён из шаблонов. |
| 3 | У регистрации нет лимита | 2026-12-10 | сделано 2026-12-14 (`130d7c6`) | 20 попыток в час с одного адреса, общий счётчик для API и веба. |
| 4 | Нет веб-страницы для смены ролей | 2026-12-10 | не сделано (P3) | Роли меняются через API. |
| 5 | SQL-лог раскрывает email и bcrypt-хэши | 2026-12-14 | сделано 2026-12-22 (`d9d9f49`) | Лог показывает `$1` вместо значений на любом уровне (`ParameterizedQueries` в [db.go](../internal/repository/db.go)). Уровни `warn` и `error` раньше не помогали: при занятом email в лог попадал весь `INSERT` с хэшем. Старые логи нужно удалить. Дополнено в тот же день: запросы через `Scan` обходили эту настройку (в них были только id), а журнал запросов хранил строку запроса с текстом поиска. Теперь значений нет и там. |
| 6 | Длинная строка или большой год дают 500 | 2026-12-14 | сделано 2026-12-22 (`d9d9f49`) | Обработчики проверяют длину, год, UTF-8 и нулевой байт (пакет [validate](../internal/validate/validate.go)) и отвечают 422, для параметра `category` 400. `translate` переводит коды 22001, 22003, 22021 и 23514 в `ErrInvalidValue`. Это запасная защита. |
| 7 | Удаление книги стирает активные выдачи | 2026-12-14 | сделано 2026-12-22 (`d9d9f49`) | Решение: книгу нельзя удалить, пока её экземпляр на руках (409). Когда всё вернули, она удаляется вместе с историей выдач. Правило проверяет триггер в БД ([000006](../migrations/000006_keep_active_loans.up.sql)), поэтому одновременная выдача его не обойдёт. `ON DELETE RESTRICT` не подошёл: он запретил бы удалять и книги, которые давно вернули. |
| 8 | Форма автора сохраняет заглушку как bio | 2026-12-14 | сделано 2026-12-22 (`d9d9f49`) | Форма показывает только сохранённую биографию, пустая остаётся `NULL`. Текст «No biography yet.» виден только в списке. Биографии, которые форма уже испортила, миграция не исправляет. |
| 9 | Лимит входа обходится параллельными запросами | 2026-12-14 | сделано 2026-12-22 (`3d453eb`) | Попытка занимает место до проверки пароля, одним шагом с проверкой лимита ([ratelimit.go](../internal/ratelimit/ratelimit.go)). Верный пароль и ошибка сервера место освобождают. Из 50 параллельных паролей раньше проверялись все, теперь 5. Регистрация работает так же. Клиент IPv6 считается по сети /64, вместо email хранится хэш, веб-форма не больше 1 МиБ. |
| 10 | Можно снять роль admin с последнего администратора | 2026-12-14 | сделано 2026-12-22 (`3d453eb`) | API отвечает 409. Смена роли блокирует строки всех администраторов ([user_repository.go](../internal/repository/user_repository.go)), поэтому двое не могут одновременно понизить друг друга. |
| 11 | Выход не отзывает сессию | 2026-12-14 | не сделано (P3) | `POST /logout` только удаляет cookie. Токен из неё остаётся действительным до 12 часов. |
| 12 | Флаг `Secure` у cookie зависит от заголовка клиента | 2026-12-14 | не сделано (P3) | Код верит `X-Forwarded-Proto` от любого клиента и не учитывает `TRUSTED_PROXIES` ([session.go:212](../internal/handler/web/session.go#L212)). Если прокси не ставит этот заголовок, cookie уходит без `Secure`. Исправление: настройка `COOKIE_SECURE`. |
| 13 | Разные коды для занятого email | 2026-12-14 | не сделано (P3) | API отвечает 422 `duplicate_email` ([auth_handler.go:76](../internal/handler/auth_handler.go#L76)), веб отвечает 409. Другие конфликты в API дают 409. |
| 14 | `GET /api/v1/users` без пагинации | 2026-12-14 | не сделано (P3) | Ответ содержит всех пользователей сразу. Так же работают списки авторов, категорий, экземпляров и своих выдач. Страницы есть у книг и у общего списка выдач. |
| 15 | Пробелы в экземплярах и выдачах | 2026-12-14 | частично 2026-12-22 (P2), остальное P3 | Сделано: у персонала есть список выдач `GET /api/v1/loans` с фильтрами по статусу, инвентарному номеру и email. Книгу можно выдать по email читателя, поэтому библиотекарю не нужен список аккаунтов ([loan_handler.go](../internal/handler/loan_handler.go)). Осталось: нельзя изменить статус экземпляра или удалить его, для выдач нет веб-страниц, `books.status = checked_out` не связан с выдачами (это два источника правды). |
| 16 | Postgres открыт на всех интерфейсах | 2026-12-14 | не сделано (P3) | `docker-compose.yml` публикует `5432:5432` ([docker-compose.yml:10](../docker-compose.yml#L10)) с паролем `libratrack`. Лучше `127.0.0.1:5432:5432`. |
| 17 | Открытый редирект после входа | 2026-12-21 | сделано 2026-12-22 (`d9d9f49`) | `next=/./\host` проходил проверку, `http.Redirect` сокращал его до `/\host`, и браузер открывал чужой сайт. Теперь `safeNext` не принимает адрес с обратной косой чертой ([session.go](../internal/handler/web/session.go)). |
| 18 | Ошибки htmx не видны | 2026-12-21 | сделано 2026-12-22 (`d9d9f49`) | При ответе 4xx или 5xx на удаление страница не менялась. Теперь [forms.js](../web/static/js/forms.js) показывает уведомление с причиной. |
| 19 | `ADMIN_EMAIL` повышает чужой аккаунт | 2026-12-21 | сделано 2026-12-22 (`3d453eb`) | Аккаунт получает роль, только если `ADMIN_PASSWORD` совпадает с его паролем. Иначе сервер не стартует и называет id и дату создания аккаунта ([bootstrap.go](../internal/app/bootstrap.go)). Если задан один `ADMIN_EMAIL`, роль выдаётся, а в лог пишется предупреждение. |
| 20 | Живой поиск теряет текст | 2026-12-21 | сделано 2026-12-22 (`7b2d590`) | Ответ заменяет только блок с результатами, поле ввода остаётся на странице ([search_form.templ](../web/templates/partials/search_form.templ)). Адрес меняется вместе с поиском, но история браузера не получает запись на каждую паузу. Пустой результат теперь объяснён: «No books match your search.» |
| 21 | Авторы в вебе различаются по имени | 2026-12-21 | сделано 2026-12-22 (`7b2d590`) | Адрес автора содержит id: `/authors/{id}/edit`. Тёзки остаются отдельными записями, правка одного не меняет другого. Если книга получает соавтора, её автор не заменяется тёзкой. Ошибки видны в самой форме, введённый текст не теряется. Осталось: форма книги принимает только имена, поэтому новая книга получает того тёзку, который добавлен первым. |
| 22 | Пробелы в тестах | 2026-12-21 | сделано 2026-12-22 (P2) | HTTP-тесты на PostgreSQL ([postgres_test.go](../internal/app/postgres_test.go)) вызывают каждый маршрут API от имени гостя, читателя, библиотекаря и администратора, с защитой записи и без неё. Если добавить маршрут и не указать, кому он доступен, тест не пройдёт. Ещё два теста проходят полный цикл выдачи и смену роли. База для тестов теперь в общем пакете [testdb](../internal/testdb/testdb.go). |
| 23 | Опечатка в `DB_LOG_LEVEL` или `GIN_MODE` не останавливает сервер | 2026-12-21 | сделано 2026-12-22 (P2) | `config.Load` отклоняет неизвестное значение и называет допустимые ([config.go](../internal/config/config.go)). `GIN_MODE` из окружения (не из `.env`) gin читает сам ещё до `main`: при неизвестном значении программа сразу останавливается с паникой, в тексте которой есть допустимые режимы. |
| 24 | После поиска кнопка «Назад» открывает страницу без стилей | 2026-12-22 | сделано 2026-12-22 (`7b2d590`) | Полная страница и её часть для htmx имеют один адрес, и браузер брал эту часть из кэша. Теперь каждый ответ HTML имеет заголовок `Vary: HX-Request` ([render.go](../internal/handler/web/render.go)). Кроме того, htmx больше не хранит копии страниц в `localStorage`: в них оставался email пользователя после выхода. |

## Аудит 2026-12-21

Второй анализ всего проекта, коммит `6f972ea`. **Оценка: 7,5 из 10** (1 декабря было 6,5). Это экспертная оценка. Она описывает проект до исправлений 2026-12-22, после них новую оценку не ставили.

| Область | 1 декабря | 21 декабря | Что снижало оценку 21 декабря |
|---|---|---|---|
| API | 7 | 9 | неверный ввод давал 500 |
| Архитектура и слои | 4 | 8 | пакет `auth` читает `JWT_SECRET` мимо `config` |
| БД и миграции | 7 | 7 | удаление книги стирало активные выдачи; демо-данные входят в миграции |
| Безопасность | 5 | 7 | открытый редирект, захват роли admin, обход лимита входа, хэши в логе |
| Веб-интерфейс | 5 | 6 | поиск терял текст, ошибки не показывались, авторы различались по имени |
| Тесты | 6 | 7 | выдачи, смена роли и защита записи в API без тестов |
| Репозиторий и документация | 3 | 7 | неверные утверждения в документах, CI без линтера и проверки уязвимостей |
| Полнота продукта | не оценивали | 5 | персонал не мог найти и закрыть выдачу |

**Статус.** Аудит нашёл 5 проблем P1 и 10 проблем P2. Все P1 и девять P2 исправлены 2026-12-22. Десятая P2 (выдачи) исправлена для API, веб-страницы остаются в списке P3. Подробности: пункты 5–10, 15 и 17–23 таблицы выше и §4, п. 8.

### Что осталось (P3)

Список проверен 2026-12-22 на работающем сервере и по коду.

**Безопасность**
- Выход не отзывает токен (п. 11).
- Флаг `Secure` у cookie зависит от заголовка клиента (п. 12).
- `%0A` в адресе начинает новую строку в журнале запросов, поэтому запись можно подделать.
- Postgres открыт на всех интерфейсах (п. 16).
- Зависимости устарели (`pgx` 5.5.5, `gorm`, `migrate`, `jwt`, `x/crypto`, `x/net`). CI не запускает `govulncheck`, оповещения Dependabot выключены.

**Эксплуатация**
- `/health` не проверяет базу. В Compose нет политики перезапуска. Нет структурных логов и метрик.
- Демо-данные входят в миграции и попадают в любую базу.
- У HTML нет `Cache-Control`. Статика отдаётся без `ETag`, даты и сжатия. `/static/` показывает список файлов.
- CI не собирает Docker-образ и не проверяет, что `*_templ.go` соответствуют шаблонам.
- Нет `Makefile` и линтера, security-документы лежат в корне (§7). `JWT_SECRET` читается при каждом вызове (§2).
- Ветка `main` не защищена.

**API**
- Не все списки имеют страницы (п. 14).
- Категории, авторов и экземпляры нельзя изменить или удалить (п. 15).
- `GET /books/{id}/copies` показывает `available` и для экземпляра на руках. Верное число даёт `/availability`.
- Для занятого email API отвечает 422, веб отвечает 409 (п. 13).
- ISBN хранится как введён: `978-0-13` и `978013` считаются разными.
- `HEAD` даёт 405, в ответе 201 нет `Location`.

**Веб-интерфейс**
- Нет страниц для выдач, своих книг и ролей (п. 4, 15). Статус «Available» в каталоге ставят вручную, он не связан с экземплярами.
- Нет страницы книги. В форме книги нет года и описания.
- Опечатка в категории создаёт новую категорию. Форма книги принимает только имена авторов (п. 21).
- Если двое правят одну книгу, сохраняется последняя правка, а первая теряется без сообщения.
- Таблица книг не помещается на узкий экран. Длинное название без пробелов делает страницу шире окна.
- Мелочи: 11 неиспользуемых CSS-классов, нет favicon, вкладка главной страницы называется «Project», готовые тексты биографий выдуманы, текст лимита округляет одну секунду до «1 min.», в высоких строках обрывается линия под кнопками.

**Репозиторий**
- В `LICENSE` указан автор шаблона курса.

## Контекст

Нужно было проанализировать весь проект, оценить его и предложить, что добавить, что убрать и что оставить как есть. Документ составлен в режиме «только отчёт»: код при анализе не менялся.
Учтены принятые решения: защита записи через **флаг в конфиге**, а Status/Price должны жить в **собственных колонках БД**.

Что проверено:
- прочитаны все `.go`, `.templ`, `.sql` и CI-файлы;
- `go test -race ./...`: зелёный, 48 top-level PASS;
- `gofmt -l .` и `go vet ./...`: замечаний нет;
- `go mod tidy -diff` и grep-проверки из `.github/workflows/theme8-check.yml` прогнаны вручную.

---

## Общая оценка: ~6.5 / 10

Фундамент у проекта хороший: middleware, auth, миграции и in-memory репозиторий сделаны грамотно. Но на нём видны слои нескольких заданий (темы 7, 8, 9 и full-stack):
- на одном пути `/api/v1/books` живут два разных контракта;
- в модели и веб-слое есть хаки, чтобы совместить оба контракта;
- `app.go` на 600 строк обходит слои handler/repository;
- много мёртвого кода и дублей;
- есть несколько настоящих багов, в том числе в скрытых тестах и в безопасности.

| Область | Оценка | Коротко |
|---|---|---|
| API по контракту (in-memory, тема 7) | 7/10 | видимые тесты зелёные, но 2–3 бага ударят по скрытым |
| Архитектура и слои | 4/10 | логика БД в замыканиях `app.go`, репозитории глотают ошибки |
| БД и миграции | 7/10 | FK/CHECK/UNIQUE на месте, мелкие недочёты |
| Безопасность | 5/10 | SQL-инъекция, открытая запись, timing-атака, документы утверждают то, чего нет |
| Веб-UI (templ + htmx) | 5/10 | в памяти работает, при работе с БД портит данные |
| Тесты | 6/10 | их много, но часть — пустые smoke-заглушки |
| Репозиторий и документация | 3/10 | бинарник в git, шаблонный README, Swagger-заглушка |

Прикидка по рубрике из README:
- видимые тесты: ~40/40;
- gofmt/vet: 5/5;
- скрытые тесты: под угрозой, есть минимум 2 известных бага;
- качество: ~7–9/15, мешают README, Swagger и `app.go`.

---

## 1. Критичные баги (P0)

1. **Паника на огромной странице.** Файлы: [book_handler.go:98](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/book_handler.go#L98) и [app.go:355](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L355).
   - При `page=9223372036854775807` выражение `(page-1)*limit` переполняется в `-20`, затем `books[-20:-10]` вызывает панику и ответ 500. README прямо требует, чтобы такого не было, так что это почти наверняка скрытый тест.
   - Исправление: до умножения проверить `if page-1 >= (len(books)+limit-1)/limit { return [] }`. В режиме с БД сначала защититься от переполнения, потом передать `Offset/Limit` в SQL.
2. **Фильтр не чувствителен к регистру.** Файл: [book_handler.go:88-91](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/book_handler.go#L88-L91).
   - Сейчас используются `strings.EqualFold` и `TrimSpace`, а контракт требует точного совпадения с учётом регистра. `?category=Programming` найдёт `programming`.
   - Исправление: `f := c.Query("category"); if f != "" && book.Category.Name == f`.
3. **Неизвестный маршрут отвечает `text/plain`.** Gin по умолчанию отдаёт «404 page not found», а контракт требует JSON во всех ответах, кроме 204.
   - Исправление: добавить `router.NoRoute` и `router.NoMethod`, которые возвращают JSON-конверт с кодом `not_found`.
4. **SQL-инъекция.** Файл: [auth_handler.go:161-163](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/auth_handler.go#L161-L163).
   - Вызов `db.First(&user, c.Param("id"))`: GORM трактует нечисловую строку как сырое SQL-условие. Это описано в разделе Security документации GORM. Запрос `PUT /api/v1/users/1=1/role` выполнит `WHERE 1=1`.
   - Эндпоинт доступен только admin, но инъекция настоящая.
   - Исправление: `parsePathID`, при ошибке 400 `invalid_id`.
5. **Веб-UI портит данные в режиме с БД.**
   - [render.go:202-214](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/render.go#L202-L214) генерирует ISBN из названия (`BOOK-1984`) и упаковывает `status|price` в `description`.
   - [book_repository.go:74-82](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/repository/book_repository.go#L74-L82) перезаписывает этими значениями настоящие ISBN и описание. Одно редактирование «1984» в UI уничтожает ISBN `9780451524935` и описание.
   - Две книги с одинаковым названием дают одинаковый ISBN. Срабатывает unique-ограничение, `Create` молча глотает ошибку, а UI показывает редирект, как будто всё сохранилось.
   - Исправление (принятое решение): миграция `000004` добавляет `books.status VARCHAR(32) NOT NULL DEFAULT 'available' CHECK (status IN ('available','checked_out','archived'))` и `books.price NUMERIC(10,2) NULL CHECK (price >= 0)`. В `model.Book` появляются поля `Status` и `Price`, в форме — отдельное поле ISBN. `normalizeISBN` и `parseStoredMetadata` удаляются.
6. **Стирается bio автора.** Файл: [book_repository.go:157-162](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/repository/book_repository.go#L157-L162).
   - Если у входящего автора нет bio (веб-форма его никогда не шлёт), то у существующего автора bio обнуляется. Создание книги «George Orwell» через UI стирает его сидовую биографию.
   - Исправление: обновлять bio, только если `incomingBio != nil`.
7. **Гонка данных.** Файл: [authors.go:93-100](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/authors.go#L93-L100).
   - `book.Authors[i] = author` пишет в срез, который делит массив с копией внутри in-memory репозитория. Запись идёт вне мьютекса, параллельно с JSON-кодированием в GET. README явно предупреждает именно об этой ошибке.
   - Исправление: глубоко копировать книгу (`Authors` и указатели `*int`/`*string`) в `InMemoryBookRepository` на входе и выходе.
8. **Три проверки `theme8-check.yml` сейчас провалятся:**
   - Non-ASCII: символ `·` в [login_templ.go:124](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/web/templates/pages/login_templ.go#L124) (источник — `login.templ`) и в [start_login_test.go:100](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/start_login_test.go#L100). Нужно заменить на `-` или `&middot;`.
   - `AutoMigrate` в [book_repository_gorm_test.go:17](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/repository/book_repository_gorm_test.go#L17). Схему нужно создавать через `RunMigrations` на `TEST_DATABASE_URL`.
   - `go mod tidy`: `gorm.io/driver/sqlite` импортируется напрямую, но помечен `// indirect`. После перехода на Postgres-тесты sqlite можно убрать совсем, заодно уйдёт зависимость от CGO.
9. **Ложные утверждения в [security_audit.md](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/security_audit.md).** Пункт 2 «Fixed Now» говорит, что create/update книг защищены. На деле маршруты в [app.go:254-463](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L254-L463) открыты, а `createBookRestrictedHandler` и `updateBookRestrictedHandler` нигде не подключены. На защите это всплывёт.

## 2. Безопасность (P1)

- **Флаг для защиты записи (принятое решение).**
  - В конфиг добавляется `REQUIRE_AUTH_FOR_WRITES` (bool, по умолчанию `false`).
  - Все POST/PUT/DELETE для books, categories, authors и copies регистрируются в группе. Если флаг включён, группа получает `AuthMiddleware()` и `RequireRole("librarian","admin")`.
  - Theme8 smoke-тест этот флаг не выставляет и останется зелёным. Документы должны честно описывать такое поведение.
  - Веб-формы (`POST/DELETE /books`) при включённом флаге тоже нужно закрыть.
- **Timing-перебор пользователей.** Файл: [auth_handler.go:89-102](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/auth_handler.go#L89-L102). Для неизвестного email ответ приходит сразу, для известного bcrypt занимает около 80 мс. Исправление: при отсутствии пользователя сравнивать с заранее посчитанным фиктивным хэшем.
- **Регистрация.**
  - `TrimSpace(password)` молча меняет пароль пользователя.
  - Нет ограничений длины. Пароль длиннее 72 байт даёт `bcrypt.ErrPasswordTooLong` и ответ 500. Нужна проверка 8..72 байт и `net/mail.ParseAddress` для email.
- **Гонки «проверил, потом вставил».** Касается email, имени категории, ISBN и inventory_no: при двух параллельных запросах второй получает 500. Исправление: включить `gorm.Config{TranslateError: true}`, ловить `errors.Is(err, gorm.ErrDuplicatedKey)` и отвечать 409, а предварительный SELECT убрать.
- **JWT.**
  - Добавить `jwt.WithValidMethods([]string{"HS256"})` и `jwt.WithExpirationRequired()`.
  - Секрет читать один раз из конфига.
  - Если `JWT_SECRET` пуст, `main` должен падать (`log.Fatal`), а не только писать в лог ([main.go:21](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/cmd/api/main.go#L21)).
- **Нет способа создать первого admin**, потому что регистрация всегда выдаёт роль reader. Нужен bootstrap из `ADMIN_EMAIL`/`ADMIN_PASSWORD` при старте.
- **HTTP-сервер без таймаутов.** [main.go:33](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/cmd/api/main.go#L33) уязвим к slowloris (gosec G114). Нужен `http.Server{ReadHeaderTimeout: 5s, ...}` и graceful shutdown через `signal.NotifyContext` + `srv.Shutdown`.
- **Cookie профиля.**
  - Fallback-секрет `"libratrack-local-demo-secret"` в [render.go:135-141](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/render.go#L135-L141): в release-режиме нужно хотя бы предупреждение.
  - Нужен флаг `Secure`.
  - Страница `/login` на самом деле форма профиля, а не вход. Рядом с настоящим JWT это сбивает с толку, лучше назвать её `/profile`.
- **htmx с unpkg без SRI** ([layout.templ:11](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/web/templates/layout.templ#L11)). Добавить `integrity` или положить файл в `web/static`. `/static/js/main.js` ([layout.templ:14](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/web/templates/layout.templ#L14)) не существует и даёт 404 на каждой странице.

## 3. Архитектура и чистота кода (P2)

**3.1 Два контракта на одном пути.**
- `NewRouter()` в памяти отдаёт плоские строки `author`/`category` (тема 7). `NewRouterWithDB()` работает со связями `category_id`/`author_ids` (тема 8).
- Чтобы обслужить оба контракта, `model.Book` одновременно служит GORM-сущностью и содержит кастомные `MarshalJSON`/`UnmarshalJSON` плюс `LegacyAuthor`/`LegacyCategory`.
- Рекомендация: `model.Book` оставить чистой сущностью, а в `handler` завести явные DTO двух видов:
  - `FlatBook{Request,Response}` для темы 7;
  - `Book{Request,Response}` вместо `buildBookResponse` на `gin.H`.

**3.2 `app.go` на 600 строк.**
- Категории, авторы, книги, копии и availability написаны замыканиями с `*gorm.DB`.
- При этом `author_handler.go`, `category_handler.go` и `copy_handler.go` — заглушки с `{"status":"ok"}`.
- `AuthorRepository`, `CategoryRepository` и `CopyRepository` существуют, но не используются.
- Логику нужно перенести в handler (HTTP) и repository (БД). Эти файлы **обязательны для theme8**: их надо заполнить, а не удалять. В `app.go` останется около 100 строк связывания.

**3.3 Репозитории без ошибок.**
- `BookRepository` возвращает `(Book, bool)`, а GORM-реализация глотает все ошибки:
  - `Create` возвращает ID 0;
  - `Delete` возвращает `true` даже для 0 строк;
  - `List` возвращает `nil`.
- `ErrNotFound` объявлен, но нигде не используется.
- Целевой интерфейс:

  ```go
  type BookRepository interface {
      Create(ctx context.Context, b model.Book) (model.Book, error)
      GetByID(ctx context.Context, id int) (model.Book, error)     // ErrNotFound
      Update(ctx context.Context, id int, b model.Book) (model.Book, error)
      Delete(ctx context.Context, id int) error
      List(ctx context.Context, f ListFilter) ([]model.Book, error) // фильтр + offset/limit внутри
  }
  ```

- Плюс `ErrConflict` и одна функция, которая переводит ошибки в HTTP-ответы.
- Передавать `c.Request.Context()`, а не `context.Background()`.
- Убрать защитные проверки `if r.db == nil`: они нужны только smoke-тестам.
- Привести типы id к одному: модели используют `int`, а репозитории принимают `uint`.

**3.4 Дубли.**
- Ответ с ошибкой собирается по-разному: `writeError`, `writeAPIError`, неиспользуемый `respondError` и ещё около 20 inline-вызовов `gin.H{"error":...}` в auth и middleware. Нужен один хелпер в [handler/errors.go](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/errors.go): файл обязателен, поэтому хелпер логично положить туда. Коды стоит вынести в константы.
- Создание и обновление книги написано 4 раза: [app.go:257-316](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L257-L316), [app.go:387-450](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L387-L450) и две мёртвые копии в [auth_routes.go:64-194](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/auth_routes.go#L64-L194).
- Разбор пагинации написан дважды. Нужен один `ParsePagination` с безопасным от переполнения offset.
- `parseID` (uint32, допускает 0) и `parsePathID` (Atoi, только >0) имеют разную семантику без явной причины.

**3.5 Удалить мёртвый код:**
- `createBookRestrictedHandler` и `updateBookRestrictedHandler`, 130 строк;
- `respondError`;
- `repository.Migrate()`, который ничего не делает;
- `UpdateProfileRequest`, нигде не используется, хотя документы на него ссылаются;
- `web.CreateBookPage` и `web.SearchBooks`, на них нет маршрутов;
- пустой код `if b.CategoryID == 0 { b.CategoryID = 0 }` в [book.go:103-105](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/model/book.go#L103-L105);
- недостижимую ветку `case` в [render.go:266](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/render.go#L266);
- `.verify_swagger.go`;
- `DeleteAuthor` в [authors.go:114-143](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/authors.go#L114-L143): первый цикл всегда делает редирект, второй недостижим;
- `CreateAuthor`: создаёт фейковую книгу «Author profile: X» с ISBN `AUTHOR-X`, а собственные тесты проекта требуют не показывать create/delete. Маршрут нужно убрать или переделать через `AuthorRepository`;
- заглушки `/loans` и `/me/loans`: они возвращают фейковые 201 и `loan_created`, ничего не сохраняя. Лучше 501 Not Implemented или настоящая таблица loans.

**3.6 Конфигурация.**
- `os.Getenv` разбросан по 5 пакетам.
- `NewDB` предпочитает `TEST_DATABASE_URL`, а миграции идут по `DATABASE_URL` ([db.go:13-19](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/repository/db.go#L13-L19)), так что приложение и миграции могут смотреть на разные БД.
- `main` передаёт `"migrations"` литералом, поэтому `MIGRATIONS_PATH` игнорируется.
- Решение: пакет `internal/config` с функцией `Load()` и `NewDB(dsn)`.

**3.7 Мелкие места.**
- `mountSwagger` ищет файл в 5 каталогах на диске и читает его при каждом запросе через два одинаковых хендлера. Лучше `//go:embed`, как в [web/assets.go](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/web/assets.go).
- 16 обёрток `func(c){h.X(c.Writer,c.Request)}`. Лучше `gin.WrapF`, а вместо ручного разбора пути (`parseBookIDFromRequestPath`, `parseAuthorNameFromPath`) использовать `c.Param`.
- `renderComponent` ([render.go:154-165](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/web/render.go#L154-L165)) пишет заголовок до рендера, а `http.Error` после ошибки — это superfluous WriteHeader. Нужно рендерить в `bytes.Buffer`.
- Из-за `json:"books"` у `Author` и `Category` в ответе появляется `"books": null`.
- GORM-теги `OnDelete:CASCADE` у `Author.Books` противоречат миграции, где стоит RESTRICT.

## 4. Производительность (P3)

1. Список книг в режиме с БД загружает **всю** таблицу с Preload и режет её в Go ([app.go:343-370](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L343-L370)). Лучше `Order("id").Limit().Offset()` в SQL: число SELECT останется постоянным, и проверка N+1 из theme8 пройдёт.
2. `author_ids` проверяются одним запросом на каждого автора ([app.go:279-287](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/app/app.go#L279-L287)). Лучше дедупликация и один `Where("id IN ?", ids).Find(&authors)` со сравнением длины.
3. Создание книги делает `Create` (связи уже вставлены), затем `Association.Replace`, затем перечитывание — это лишние запросы, и всё без транзакции. Лучше `db.Transaction`, `Omit("Category")` и одно перечитывание.
4. Предварительные SELECT на уникальность заменяются `TranslateError`: минус один запрос на каждую запись.
5. `LOWER(email)` и `LOWER(name)` в WHERE не попадают в UNIQUE-индекс. Email и так приводится к нижнему регистру при регистрации, значит можно искать `email = ?`. Для категорий нужен уникальный индекс `LOWER(name)`.
6. Индекс `idx_book_authors_book_id` лишний: его покрывает PK `(book_id, author_id)`.
7. Availability делает 2 COUNT. Достаточно одного: `count(*), count(*) FILTER (WHERE status='available')`.
8. Веб-страница авторов при работе с БД строит карточки из всех книг. Лучше `AuthorRepository` с `Preload("Books")`.
9. GORM: `SkipDefaultTransaction: true`, `PrepareStmt: true`, `SetConnMaxLifetime`/`SetConnMaxIdleTime`. Уровень логгера **Info оставить**: theme8 считает SELECT по логу.
10. In-memory `List` сортирует все id на каждый запрос. Раз id монотонные, можно хранить упорядоченный `[]int`, а фильтр и пагинацию делать внутри репозитория. Приоритет низкий.

## 5. Миграции

- Уже применённые миграции не редактировать, все изменения вносить новой `000004`:
  - `status` и `price`;
  - триггер `updated_at` для `books`: сейчас он есть у всех таблиц, кроме books;
  - удаление лишнего индекса;
  - `UNIQUE (LOWER(name))` для категорий;
  - `password_hash SET NOT NULL`.
- `000001.down` не удаляет функцию `set_updated_at()`.
- `000002.down` делает `DELETE FROM` по всем таблицам, включая пользователей и книги, созданные вручную. Удалять нужно только сидовые строки (по ISBN и именам).

## 6. Тесты

- Пустые smoke-тесты стоит заменить настоящими:
  - [book_handler_smoke_test.go](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/handler/book_handler_smoke_test.go) проверяет только `!= nil`;
  - [copy_repository_test.go](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/repository/copy_repository_test.go) проверяет поведение с nil DB;
  - [book_smoke_test.go](https://github.com/ArtKonon/7-RestAPI/blob/f7fd4cb/internal/model/book_smoke_test.go) тестирует Legacy-хак.
- Добавить:
  - интеграционные тесты репозиториев на Postgres (`TEST_DATABASE_URL` + `RunMigrations`); theme8 эту переменную выставляет;
  - свои регрессионные тесты на граничные случаи скрытых тестов: огромный `page`, регистр фильтра, JSON на неизвестный маршрут, мусор после JSON-тела;
  - `AuthMiddleware`: нет заголовка, чужая схема, плохая подпись, истёкший токен, `alg=none`;
  - Register/Login: дубликат email, одинаковый ответ для неизвестного email и неверного пароля;
  - `UpdateUserRole` с некорректным id даёт 400;
  - веб в режиме с БД: обновление сохраняет ISBN и описание.
- **Нельзя менять:** `internal/app/stage*_test.go`, `helpers_test.go`, `variants_test.go`, `scripts/`, `.github/workflows/ci.yml` (контроль по checksum).

## 7. Репозиторий, документация, DevOps

- В git лежит `bin/api`, 38 MB Mach-O. Нужно `git rm --cached bin/api` и добавить `/bin/` в `.gitignore`. `.git` уже весит около 20 MB.
- `.DS_Store` под контролем версий: удалить из git и добавить в `.gitignore`.
- **README всё ещё шаблонный.** §7 задания требует секцию «как запустить / что реализовано / какие решения», она входит в 15 баллов качества.
- **Swagger — заглушка** со списком из 4 эндпоинтов. Нужна настоящая OpenAPI 3 спецификация (`swagger/openapi.yaml`: схемы, конверт ошибки, bearer) и Swagger UI. Theme8 проверяет только код 200 на `/swagger/index.html`.
- В `.env.example` не хватает `JWT_SECRET`, `COOKIE_SECRET`, `MIGRATIONS_PATH`, `REQUIRE_AUTH_FOR_WRITES` и `GIN_MODE`.
- В `docker-compose.yml` ключ `version: "3.9"` устарел, Compose v2 выдаёт предупреждение. По желанию: `Dockerfile` (multi-stage) и сервис `app`.
- Добавить:
  - `Makefile`: run, test, lint, templ, migrate, compose;
  - `golangci-lint` отдельным workflow, потому что `ci.yml` менять нельзя. `unused` и `staticcheck` нашли бы весь мёртвый код, `gosec` — G114.
- `security_*.md/txt` перенести в `docs/` и сделать правдивыми.
- В `main` выставить `gin.SetMode(release)`: сейчас debug-вывод засоряет логи.
- История коммитов («Full-stack 2», «PROBLEM FIX 3», «almost finished») ничего не говорит о содержании, а она входит в оценку. Дальше лучше писать сообщения, которые описывают изменение.
- `ci.yml` закрепляет Go 1.22, а `go.mod` требует 1.26. Сейчас это работает через автозагрузку toolchain; директиву `go` дальше не поднимать.

## 8. Что менять не нужно

- Middleware:
  - `Recovery`: клиент получает общий 500, детали уходят только в лог;
  - `CORS`: OPTIONS отвечает 204, заголовок стоит на каждом ответе;
  - `Logger`: тела запросов не логируются.
- In-memory репозиторий:
  - `RWMutex`, id не переиспользуются, порядок по отсортированным id, время в UTC;
  - новое хранилище на каждый `NewRouter()`, без глобального состояния.
- `parseID` через `ParseUint(s,10,32)` точно соответствует контракту: отклоняет `-1`, `1.5`, `+1` и переполнение, а `0` даёт 404.
- `PUT`: порядок проверок 400 → 422 → 404, `created_at` сохраняется.
- Валидация типов через типизированный unmarshal: неверные типы сразу дают 422.
- Auth:
  - bcrypt, HS256 с проверкой алгоритма, одинаковый 401 при логине;
  - `PasswordHash json:"-"`, DTO для Register/Login;
  - вариадический `RequireRole`, `AuthMiddleware` стоит перед `RequireRole`.
- Миграции: FK с правилами ON DELETE, CHECK, UNIQUE, идемпотентный сид (`ON CONFLICT DO NOTHING`), пары up/down.
- N+1 решён через `Preload`.
- templ: автоэкранирование (нет `templ.Raw`), частичный рендер для `HX-Request`, `embed.FS` для статики, HMAC-cookie с `hmac.Equal`.
- Структура каталогов `cmd/` + `internal/{app,auth,handler,middleware,model,repository}` + `web/` выбрана правильно. Проблема только в том, что `app.go` её обходит.

## 9. Порядок работ (если решите исправлять)

| Приоритет | Что | Зачем |
|---|---|---|
| P0 | §1.1–1.3 (пагинация, регистр фильтра, NoRoute JSON) | скрытые тесты, 20 баллов |
| P0 | §1.8 (non-ASCII, AutoMigrate, tidy) | зелёный theme8 |
| P0 | §1.4–1.7 (SQL-инъекция, порча данных, гонка) | корректность и безопасность |
| P1 | README, настоящий Swagger, честные security-документы и флаг | 15 баллов качества и защита |
| P1 | `bin/api` и `.DS_Store` из git, удаление мёртвого кода | гигиена |
| P2 | разнести `app.go` по handler/repository с ошибками, DTO, config | слои, оценка качества |
| P3 | SQL-пагинация, `IN`-запрос, `TranslateError`, индексы, таймауты сервера, линтер | производительность и надёжность |


## Как проверить выводы отчёта (команды только на чтение)

- `go test -race -count=1 ./...`: зелёный, 48 PASS.
- `go mod tidy -diff`: показывает перенос `gorm.io/driver/sqlite` в прямые зависимости.
- `grep -rnP '[^\x00-\x7F]' --include='*.go' .`: 2 файла с `·`.
- `grep -rn AutoMigrate --include='*.go' .`: 1 вхождение в тесте.
- Пагинация: `docker compose up -d` и `go run ./cmd/api`, затем `curl -i 'localhost:8080/api/v1/books?page=9223372036854775807'` даёт 500.
- Неизвестный маршрут: `curl -i localhost:8080/api/v1/nope` показывает `Content-Type: text/plain`.
