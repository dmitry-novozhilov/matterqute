// Package config — список серверов и токены сессий.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

const appName = "matterqute"

// Server — сервер, на который пользователь уже входил.
type Server struct {
	URL      string `json:"url"`
	LoginID  string `json:"login_id"` // что вводили в поле логина, чтобы подставить при повторном входе
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	// Канал, открытый последним: с него начинаем при следующем запуске.
	LastChannel string `json:"last_channel,omitempty"`
}

type Config struct {
	Servers        []Server       `json:"servers"`
	Active         string         `json:"active"`               // URL сервера, открытого последним
	Theme          string         `json:"theme,omitempty"`      // system, light, dark; пусто — system
	Window         Window         `json:"window,omitzero"`      // окно и колонки, как их оставили
	Fonts          Fonts          `json:"fonts,omitzero"`       // шрифты сайдбара, ленты, моноширинного; пусто — по дизайну
	Zoom           int            `json:"zoom,omitempty"`       // масштаб шрифтов, %; 0 — 100
	EmojiSize      int            `json:"emoji_size,omitempty"` // сторона эмодзи, px; 0 — 24
	Tray           Tray           `json:"tray,omitzero"`        // цвета значка в трее; пусто — по панели
	FormatBar      bool           `json:"format_bar,omitempty"` // панель оформления над полем ввода
	Typing         Typing         `json:"typing,omitzero"`      // «печатает…»: показывать ли и сообщать ли
	ChatBackground ChatBackground `json:"chat_background,omitzero"`
	// NoTaskbarAlert — не мигать значком окна на панели задач при уведомлении.
	NoTaskbarAlert bool `json:"no_taskbar_alert,omitempty"`
	// NoSpellcheck — не проверять орфографию в поле ввода.
	NoSpellcheck bool `json:"no_spellcheck,omitempty"`

	path string
}

// ChatBackground — цветные поля авторов в светлой теме. Пустая текстура —
// встроенная по умолчанию; "none" — без фактуры, "file" — картинка из File.
type ChatBackground struct {
	Disabled   bool   `json:"disabled,omitempty"`
	Texture    string `json:"texture,omitempty"`
	File       string `json:"file,omitempty"`
	Brightness *int   `json:"brightness,omitempty"` // насыщенность, 0–100; nil — по умолчанию
	Lightness  *int   `json:"lightness,omitempty"`  // светлость HSL в процентах; nil — по теме
}

// Tray — значок в трее: цвета (#rrggbb, пусто — по теме панели) и размер цифр.
type Tray struct {
	Idle     string `json:"idle,omitempty"`     // нового нет
	Unread   string `json:"unread,omitempty"`   // новые сообщения в каналах, но не мне
	Mentions string `json:"mentions,omitempty"` // сообщения мне: упоминания и лички
	Digits   int    `json:"digits,omitempty"`   // размер цифр, % высоты значка; 0 — сами по облачку
}

// Typing — «печатает…»; нули — как по умолчанию: показывать и сообщать.
type Typing struct {
	Hide   bool `json:"hide,omitempty"`    // не показывать, кто печатает
	NoSend bool `json:"no_send,omitempty"` // не сообщать, что печатаю я
}

// Fonts — шрифты, выбранные в «Вид → Шрифты…».
type Fonts struct {
	Sidebar Font `json:"sidebar,omitzero"`
	Feed    Font `json:"feed,omitzero"` // текст сообщений и поле ввода
	Mono    Font `json:"mono,omitzero"` // код, время сообщений
}

// Font — семейство и размер в пикселях; пусто или 0 — по дизайну.
type Font struct {
	Family string `json:"family,omitempty"`
	Size   int    `json:"size,omitempty"`
}

// Window — окно и колонки с прошлого запуска; нули — как по умолчанию.
type Window struct {
	Geometry []byte `json:"geometry,omitempty"` // QWidget::saveGeometry: место, размер, развёрнуто ли
	Sidebar  int    `json:"sidebar,omitempty"`  // ширина сайдбара, px
	Thread   int    `json:"thread,omitempty"`   // ширина панели треда, px
}

// Dir — каталог настроек, ~/.config/matterqute на Linux.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config dir: %w", err)
	}
	return filepath.Join(base, appName), nil
}

// CacheDir — каталог кэша (картинки, вложения), ~/.cache/matterqute на Linux.
func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("cache dir: %w", err)
	}
	return filepath.Join(base, appName), nil
}

// Load читает config.json из dir; если файла нет — пустой конфиг.
func Load(dir string) (*Config, error) {
	c := &Config{path: filepath.Join(dir, "config.json")}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", c.path, err)
	}
	return c, nil
}

func (c *Config) Save() error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	return WriteFileAtomic(c.path, append(data, '\n'), 0o644)
}

// Server возвращает сервер по URL или nil.
func (c *Config) Server(url string) *Server {
	for i := range c.Servers {
		if c.Servers[i].URL == url {
			return &c.Servers[i]
		}
	}
	return nil
}

// ActiveServer — последний открытый сервер или nil.
func (c *Config) ActiveServer() *Server {
	return c.Server(c.Active)
}

// Upsert добавляет сервер или обновляет запись с тем же URL и делает его активным.
func (c *Config) Upsert(s Server) {
	c.Active = s.URL
	if old := c.Server(s.URL); old != nil {
		*old = s
		return
	}
	c.Servers = append(c.Servers, s)
}

// Remove убирает сервер из списка; если он был активным — активен первый
// оставшийся (или никакой).
func (c *Config) Remove(url string) {
	c.Servers = slices.DeleteFunc(c.Servers, func(s Server) bool { return s.URL == url })
	if c.Active == url {
		c.Active = ""
		if len(c.Servers) > 0 {
			c.Active = c.Servers[0].URL
		}
	}
}

// ScheduledPath — файл отложенных сообщений сервера serverURL, которые
// отправляет приложение (рядом с config.json); пусто — настройки без файла.
func (c *Config) ScheduledPath(serverURL string) string {
	if c.path == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(serverURL))
	return filepath.Join(filepath.Dir(c.path), "scheduled", hex.EncodeToString(sum[:8])+".json")
}

// DraftsPath — файл черновиков сервера serverURL, если их не хранит сам
// сервер (рядом с config.json); пусто — настройки без файла.
func (c *Config) DraftsPath(serverURL string) string {
	if c.path == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(serverURL))
	return filepath.Join(filepath.Dir(c.path), "drafts", hex.EncodeToString(sum[:8])+".json")
}

// WriteFileAtomic — файл целиком или никак: через временный рядом и rename;
// каталог создаётся с правами 0700.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return fmt.Errorf("chmod %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
