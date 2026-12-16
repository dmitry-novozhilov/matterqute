package desktop

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type schemeCommand func(ctx context.Context, name string, args ...string) (string, error)

func runSchemeCommand(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// SchemeHandler — системный обработчик mattermost:// по данным xdg-mime.
func SchemeHandler(ctx context.Context) (string, error) {
	return schemeHandler(ctx, runSchemeCommand)
}

func schemeHandler(ctx context.Context, run schemeCommand) (string, error) {
	return run(ctx, "xdg-mime", "query", "default", Scheme)
}

// EnsureScheme восстанавливает ассоциацию только после установки ярлыка.
// Без --install запуск из распакованного архива не меняет настройки системы.
func EnsureScheme(ctx context.Context, dataDir string, log *slog.Logger) {
	ensureScheme(ctx, dataDir, log, runSchemeCommand)
}

func ensureScheme(ctx context.Context, dataDir string, log *slog.Logger, run schemeCommand) {
	entry := entryPath(dataDir)
	info, err := os.Stat(entry)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		log.Warn("check mattermost:// handler", "entry", entry, "err", err)
		return
	}
	if !info.Mode().IsRegular() {
		return
	}

	handler, err := schemeHandler(ctx, run)
	if err == nil && handler != ID {
		log.Info("restore mattermost:// handler", "xdg-mime", handler)
		registerScheme(ctx, dataDir, log, run)
		return
	}
	// У некоторых окружений свой обработчик поверх xdg-mime. Например,
	// XFCE не поддерживает эту команду, поэтому ошибка не повод что-то менять.
	handler, err = run(ctx, "xdg-settings", "get", "default-url-scheme-handler", "mattermost")
	if err == nil && handler != "" && handler != ID {
		log.Info("restore mattermost:// handler", "xdg-settings", handler)
		registerScheme(ctx, dataDir, log, run)
	}
}

// RegisterScheme обновляет базу ярлыков и выставляет обработчик по умолчанию.
func RegisterScheme(ctx context.Context, dataDir string, log *slog.Logger) {
	registerScheme(ctx, dataDir, log, runSchemeCommand)
}

func registerScheme(ctx context.Context, dataDir string, log *slog.Logger, run schemeCommand) {
	// xdg-mime молча ничего не пишет, если каталога настроек ещё нет.
	if dir, err := os.UserConfigDir(); err == nil {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Warn("create config directory for mattermost:// handler", "dir", dir, "err", err)
		}
	}
	for _, args := range [][]string{
		{"update-desktop-database", filepath.Join(dataDir, "applications")},
		{"xdg-mime", "default", ID, Scheme},
		{"xdg-settings", "set", "default-url-scheme-handler", "mattermost", ID},
	} {
		if out, err := run(ctx, args[0], args[1:]...); err != nil {
			log.Warn("register mattermost:// handler", "command", strings.Join(args, " "), "err", err, "output", out)
		}
	}
}
