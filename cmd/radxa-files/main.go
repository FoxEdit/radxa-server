package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"radxa-files/internal/transfer"
	"sort"
	"strings"
	"time"
)

const help = `radxa-files — обмен файлами с Radxa через SSH

По умолчанию корень — /srv/radxa-files. --root выбирает другую папку Radxa.
Пути могут быть относительными или абсолютными внутри выбранного корня.
Флаги ставьте ПЕРЕД командой.

Команды:
  list [папка]              Список файлов (по умолчанию корень)
  upload ЛОКАЛЬНЫЙ [ПУТЬ]   Загрузить один файл; ПУТЬ включает имя файла
  download ПУТЬ [ЛОКАЛЬНЫЙ] Скачать один файл
  mkdir ПАПКА              Создать папку и её родителей
  remove ПУТЬ              Удалить файл, ссылку или ПУСТУЮ папку
  help                     Эта справка

Примеры:
  radxa-files --addr 10.93.137.61 list
  radxa-files --addr 10.93.137.61 mkdir photos
  radxa-files --addr 10.93.137.61 upload ./photo.jpg photos/photo.jpg
  radxa-files --addr 10.93.137.61 download photos/photo.jpg ./copy.jpg
  radxa-files --addr 10.93.137.61 --overwrite upload ./photo.jpg photos/photo.jpg
  radxa-files --addr 10.93.137.61 remove photos/photo.jpg
  radxa-files --addr 10.93.137.61 remove photos

Другие накопители (должны быть смонтированы на Radxa):
  radxa-files --addr 192.168.50.1 --root /mnt/phone list
  radxa-files --addr 192.168.50.1 --root /mnt/phone download "/mnt/phone/Internal shared storage/DCIM/Camera/photo.jpg" ./photo.jpg
  radxa-files --addr 192.168.50.1 --root /mnt/usb upload ./file.bin file.bin
  radxa-files --addr 192.168.50.1 --root / list /mnt

--root / открывает всю файловую систему с правами SSH-пользователя.
Режим read-only смонтированного устройства сохраняется. Сам клиент устройства
не монтирует; подключённый телефон должен предоставлять файлы через MTP/FUSE.

Чтобы не повторять IP: export RADXA_ADDR=10.93.137.61
Пробелы в путях заключайте в кавычки. Каталоги целиком не передаются.
Перезапись по умолчанию запрещена. Удаление выполняется сразу, без корзины.
SSH использует known_hosts и ssh-agent. Новый ключ хоста сначала подтвердите
обычным ssh; парольный вход в клиенте отключён. Ключ с парольной фразой
предварительно загрузите командой ssh-add ~/.ssh/radxa_ed25519.

Параметры:
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}
func run() error {
	fs := flag.NewFlagSet("radxa-files", flag.ContinueOnError)
	home, _ := os.UserHomeDir()
	addr := fs.String("addr", os.Getenv("RADXA_ADDR"), "IP или имя Radxa (или RADXA_ADDR)")
	user := fs.String("user", "root", "SSH-пользователь")
	key := fs.String("key", filepath.Join(home, ".ssh/radxa_ed25519"), "Путь к приватному SSH-ключу")
	port := fs.Int("port", 22, "Порт SSH")
	server := fs.String("server", "/usr/local/bin/radxa-files-server", "Путь к серверному бинарнику")
	remoteRoot := fs.String("root", "/srv/radxa-files", "Корневая папка на Radxa; / — вся файловая система")
	overwrite := fs.Bool("overwrite", false, "Разрешить замену существующего файла")
	fs.Usage = func() { fmt.Fprint(fs.Output(), help); fs.PrintDefaults() }
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	args := fs.Args()
	if len(args) == 0 || args[0] == "help" {
		fs.Usage()
		return nil
	}
	if *addr == "" {
		return fmt.Errorf("укажите --addr IP или переменную RADXA_ADDR")
	}
	if strings.HasPrefix(*addr, "-") || strings.ContainsAny(*addr, " \t\r\n@") {
		return fmt.Errorf("некорректный адрес")
	}
	if *port < 1 || *port > 65535 {
		return fmt.Errorf("некорректный порт")
	}
	req := transfer.Request{Op: args[0], Path: ".", Overwrite: *overwrite}
	var source *os.File
	var local string
	switch req.Op {
	case "list":
		if len(args) > 2 {
			return fmt.Errorf("list [папка]")
		}
		if len(args) == 2 {
			req.Path = args[1]
		}
	case "mkdir", "remove":
		if len(args) != 2 {
			return fmt.Errorf("%s требует один путь", req.Op)
		}
		req.Path = args[1]
	case "upload":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("upload ЛОКАЛЬНЫЙ [ПУТЬ]")
		}
		f, err := os.Open(args[1])
		if err != nil {
			return err
		}
		source = f
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("можно загружать только обычные файлы")
		}
		req.Size = info.Size()
		req.Path = filepath.Base(args[1])
		if len(args) == 3 {
			req.Path = args[2]
		}
	case "download":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("download ПУТЬ [ЛОКАЛЬНЫЙ]")
		}
		req.Path = args[1]
		local = filepath.Base(req.Path)
		if len(args) == 3 {
			local = args[2]
		}
	default:
		return fmt.Errorf("неизвестная команда %q; см. help", req.Op)
	}
	p, err := transfer.ResolvePath(*remoteRoot, req.Path)
	if err != nil {
		return err
	}
	req.Path = p
	var dest *os.File
	if local != "" {
		if !*overwrite {
			if _, err := os.Lstat(local); err == nil {
				return fmt.Errorf("файл %s уже существует; используйте --overwrite", local)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		dest, err = os.CreateTemp(filepath.Dir(local), ".radxa-download-*")
		if err != nil {
			return err
		}
		defer os.Remove(dest.Name())
		defer dest.Close()
	}
	remote := "'" + strings.ReplaceAll(*server, "'", "'\\''") + "'"
	// Keep the default invocation compatible with the original server.
	if *remoteRoot != "/srv/radxa-files" {
		remote += " --root '" + strings.ReplaceAll(*remoteRoot, "'", "'\\''") + "'"
	}
	cmd := exec.Command("ssh", "-F", "/dev/null", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "-o", "Compression=no", "-o", "IdentitiesOnly=yes", "-i", *key, "-p", fmt.Sprint(*port), "-l", *user, *addr, remote)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	start := time.Now()
	if err = cmd.Start(); err != nil {
		return err
	}
	waited := false
	defer func() {
		in.Close()
		if !waited {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	sent := make(chan error, 1)
	go func() {
		err := transfer.WriteJSON(in, req)
		if err == nil && source != nil {
			_, err = io.CopyN(in, source, req.Size)
		}
		in.Close()
		sent <- err
	}()
	reader := bufio.NewReader(out)
	var res transfer.Response
	if err = transfer.ReadJSON(reader, &res); err != nil {
		return fmt.Errorf("ответ сервера: %w (проверьте SSH и путь --server)", err)
	}
	if res.Error != "" {
		return fmt.Errorf("Radxa: %s", res.Error)
	}
	if dest != nil {
		if res.Size < 0 {
			return fmt.Errorf("неверный размер ответа")
		}
		if _, err = io.CopyN(dest, reader, res.Size); err != nil {
			return fmt.Errorf("загрузка прервана: %w", err)
		}
		if err = dest.Sync(); err != nil {
			return err
		}
		if err = dest.Close(); err != nil {
			return err
		}
	}
	if err = <-sent; err != nil {
		return err
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		return err
	}
	if dest != nil {
		if *overwrite {
			err = os.Rename(dest.Name(), local)
		} else {
			err = os.Link(dest.Name(), local)
		}
		if err != nil {
			return err
		}
	}
	if req.Op == "list" {
		sort.Slice(res.Entries, func(i, j int) bool { return res.Entries[i].Name < res.Entries[j].Name })
		for _, e := range res.Entries {
			fmt.Printf("%s %12d  %q\n", e.Mode, e.Size, e.Name)
		}
		return nil
	}
	if req.Op == "upload" || req.Op == "download" {
		secs := time.Since(start).Seconds()
		fmt.Printf("Готово: %d байт, %.2f с, %.2f МБ/с\n", res.Size, secs, float64(res.Size)/secs/1e6)
	} else {
		fmt.Println("Готово")
	}
	return nil
}
