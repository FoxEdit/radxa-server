# Сайт Radxa Files

Go-сервер раздаёт сайт и API на `http://192.168.50.1/` через точку доступа Radxa.
Он слушает только адрес Wi-Fi-интерфейса, не требует отдельного входа и доступен
клиентам, подключённым к сети `Radxa-Files-5G`. Доступ к Wi-Fi означает доступ к
чтению, загрузке и удалению файлов. Публичного домена и локального DNS нет.

Сайт показывает внутреннее хранилище `/srv/radxa-files` и подключённые
`/mnt/usb/USB1`, `/mnt/usb/USB2` и т. д. USB-тома появляются в списке только
пока они действительно смонтированы. В интерфейсе есть навигация с историей
браузера, поиск и сортировка, просмотр изображений перед скачиванием, очередь
загрузки нескольких файлов, создание папки, переименование и перенос внутри
одного тома, удаление файла или пустой папки. Показано свободное место; USB-том
можно безопасно отключить. Подробности: [UX-PLAN.md](UX-PLAN.md).
Результаты проверок: [TESTS.md](TESTS.md).

Интерфейс использует Bulma 1.0.4. CSS и его лицензия лежат в
`internal/web/static/vendor/`; Go встраивает стили в бинарник. Страница не
обращается к CDN и работает без доступа Radxa к интернету. Для обновления
Bulma замените файл версии и ссылку в `internal/web/static/index.html`.

## API

| Метод и путь | Назначение |
| --- | --- |
| `GET /api/v1/volumes` | Доступные хранилища |
| `GET /api/v1/files?volume=USB1&path=dir` | Список папки |
| `GET /api/v1/storage?volume=USB1` | Общий и свободный объём в байтах |
| `GET /api/v1/content?volume=USB1&path=dir/file.bin` | Скачивание, включая HTTP Range |
| `HEAD /api/v1/content?volume=USB1&path=dir/file.bin` | Проверить существование файла перед загрузкой |
| `GET /api/v1/preview?volume=USB1&path=dir/photo.jpg` | Просмотр JPEG, PNG, WebP или GIF без сохранения в «Загрузки» |
| `PUT /api/v1/content?volume=USB1&path=dir/file.bin` | Потоковая загрузка без замены существующего файла |
| `PUT /api/v1/content?volume=USB1&path=dir/file.bin&overwrite=true` | Загрузка с заменой |
| `POST /api/v1/directories?volume=USB1&path=dir` | Создать папку |
| `POST /api/v1/move?volume=USB1` | Перенести или переименовать; JSON `{"from":"dir/a.txt","to":"other/b.txt"}` |
| `POST /api/v1/eject?volume=USB1` | Снять USB-том обычным `umount`; занятый том не отключается |
| `DELETE /api/v1/files?volume=USB1&path=dir/file.bin` | Удалить файл или пустую папку |

`volume=internal` выбирает память Radxa. Файловые данные передаются в теле
запроса без JSON и Base64. При загрузке сервер пишет временный файл рядом с
целевым и публикует его после успешной записи и синхронизации. Пути ограничены
выбранным хранилищем через Go `os.Root`.
Перед отключением USB дождитесь завершения загрузок. Если на одном устройстве
несколько томов, отключите каждый; после этого устройство можно вынуть.

## Сборка и установка

На Ubuntu в корне проекта:

```bash
GOCACHE=/tmp/radxa-go-build CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -buildvcs=false -o bin/radxa-files-web ./cmd/radxa-files-web
scp -F /dev/null -i ~/.ssh/radxa_ed25519 bin/radxa-files-web \
  root@192.168.50.1:/usr/local/bin/radxa-files-web.new
scp -F /dev/null -i ~/.ssh/radxa_ed25519 web/radxa-files-web.service \
  root@192.168.50.1:/etc/systemd/system/
ssh -F /dev/null -i ~/.ssh/radxa_ed25519 root@192.168.50.1 \
  'chmod 755 /usr/local/bin/radxa-files-web.new && mv /usr/local/bin/radxa-files-web.new /usr/local/bin/radxa-files-web && systemctl daemon-reload && systemctl enable --now radxa-files-web.service'
```

После обновления бинарника уже запущенную службу нужно перезапустить:
`systemctl restart radxa-files-web.service`. Проверка состояния:

```bash
systemctl status radxa-files-web.service
curl -I http://192.168.50.1/
curl http://192.168.50.1/api/v1/volumes
```

## Скорость

Первый замер 10 ноября 2026 года на exFAT-флешке, один файл 64 МиБ:
HTTP-загрузка 6,36 МБ/с, скачивание 7,73 МБ/с. При том же размере через
SSH-утилиту было 4,67 и 6,17 МБ/с. Это один прогон, а не гарантированная скорость.
Файлы теста удалены. Ограничение сети отдельно ещё не измерено.
