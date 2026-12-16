package ui

import (
	"net/url"
	"testing"
)

func TestDesktopLoginTarget(t *testing.T) {
	for _, tt := range []struct {
		redirect string
		wantPath string
	}{
		{"/adtech/pl/abc?returnTo=%2Fadtech", "/adtech/pl/abc"},
		{"/chat/adtech/threads/abc", "/chat/adtech/threads/abc"},
		{"", ""},
		{"adtech/pl/abc", ""},
		{"https://example.org/adtech/pl/abc", ""},
		{"//example.org/adtech/pl/abc", ""},
		{"/%2Fexample.org/adtech/pl/abc", ""},
		{"/%5Cexample.org/adtech/pl/abc", ""},
		{"/adtech/pl/%", ""},
	} {
		t.Run(tt.redirect, func(t *testing.T) {
			login := &url.URL{
				Scheme:   "mattermost",
				Host:     "mm.example.com",
				Path:     "/login",
				RawQuery: url.Values{"redirect_to": {tt.redirect}}.Encode(),
			}
			target := desktopLoginTarget(login)
			if tt.wantPath == "" {
				if target != nil {
					t.Errorf("desktopLoginTarget(%q) = %q, want nil", login, target)
				}
			} else if target == nil || target.Path != tt.wantPath {
				t.Errorf("desktopLoginTarget(%q) = %v, want path %q", login, target, tt.wantPath)
			}
		})
	}
}
