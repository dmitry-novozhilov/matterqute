package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// OpenText выбирает редактор, а не обработчик вложения по имени или
// содержимому. Если редактора нет, не пробуем открыть файл обычным способом.
func OpenText(ctx context.Context, path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "windows":
		// Сам редактор должен остаться работать после выхода из чата.
		if err := ctx.Err(); err != nil {
			return err
		}
		cmd := exec.Command("notepad.exe", path)
		if err := cmd.Start(); err != nil {
			return err
		}
		return cmd.Process.Release()
	case "darwin":
		return exec.CommandContext(ctx, "/usr/bin/open", "-t", path).Run()
	default:
		return openTextXDG(ctx, path)
	}
}

func openTextXDG(ctx context.Context, path string) error {
	out, err := exec.CommandContext(ctx, "xdg-mime", "query", "default", "text/plain").Output()
	if err != nil {
		return fmt.Errorf("xdg-mime query default text/plain: %w", err)
	}
	id := strings.TrimSpace(string(out))
	if id == "" {
		return fmt.Errorf("не выбран редактор по умолчанию для text/plain")
	}
	if filepath.Base(id) != id || !strings.HasSuffix(id, ".desktop") {
		return fmt.Errorf("xdg-mime: ожидалось имя ярлыка для text/plain, получено %.200q", id)
	}
	// Не разбираем Exec сами: gtk-launch принимает идентификатор ярлыка,
	// а gio launch — полный путь к нему.
	if launcher, err := exec.LookPath("gtk-launch"); err == nil {
		if err := exec.CommandContext(ctx, launcher, id, path).Run(); err != nil {
			return fmt.Errorf("gtk-launch %s: %w", id, err)
		}
		return nil
	}
	home, err := DataDir()
	if err != nil {
		return err
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, dir := range append([]string{home}, filepath.SplitList(dirs)...) {
		if !filepath.IsAbs(dir) {
			continue
		}
		entry := filepath.Join(dir, "applications", id)
		if st, err := os.Stat(entry); err == nil && st.Mode().IsRegular() {
			if err := exec.CommandContext(ctx, "gio", "launch", entry, path).Run(); err != nil {
				return fmt.Errorf("gio launch %s: %w", entry, err)
			}
			return nil
		}
	}
	return fmt.Errorf("не найден ярлык редактора %q в %s или %s", id, home, dirs)
}
