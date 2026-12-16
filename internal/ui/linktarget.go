package ui

import (
	"net/url"
	"strings"
)

// desktopLoginTarget извлекает внутренний путь из /login?redirect_to=… .
// Значение приходит из браузера: чужой адрес не должен открываться от имени
// приложения, а путь до сервера (при установке в подкаталог) проверяет serverOf.
func desktopLoginTarget(login *url.URL) *url.URL {
	target, err := url.ParseRequestURI(login.Query().Get("redirect_to"))
	if err != nil || target.IsAbs() || !strings.HasPrefix(target.Path, "/") ||
		strings.HasPrefix(target.Path, "//") || strings.Contains(target.Path, "\\") {
		return nil
	}
	return target
}
