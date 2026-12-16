package desktop

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEnsureScheme(t *testing.T) {
	mimeQuery := "xdg-mime query default " + Scheme
	settingsQuery := "xdg-settings get default-url-scheme-handler mattermost"
	for _, tt := range []struct {
		name        string
		installed   bool
		mime        string
		settings    string
		mimeErr     error
		settingsErr error
		wantQueries []string
		wantRepair  bool
	}{
		{name: "not installed"},
		{name: "already default", installed: true, mime: ID, settings: ID, wantQueries: []string{mimeQuery, settingsQuery}},
		{name: "missing handler", installed: true, wantQueries: []string{mimeQuery}, wantRepair: true},
		{name: "other handler", installed: true, mime: "mattermost-desktop.desktop", wantQueries: []string{mimeQuery}, wantRepair: true},
		{name: "desktop override", installed: true, mime: ID, settings: "mattermost-desktop.desktop", wantQueries: []string{mimeQuery, settingsQuery}, wantRepair: true},
		{name: "no desktop integration", installed: true, mime: ID, settingsErr: errors.New("unsupported"), wantQueries: []string{mimeQuery, settingsQuery}},
		{name: "cannot query", installed: true, mimeErr: errors.New("missing command"), settingsErr: errors.New("unsupported"), wantQueries: []string{mimeQuery, settingsQuery}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
			if tt.installed {
				if err := os.MkdirAll(filepath.Dir(entryPath(dir)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(entryPath(dir), []byte(Entry("/usr/bin/matterqute")), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var calls []string
			run := func(_ context.Context, name string, args ...string) (string, error) {
				cmd := name + " " + strings.Join(args, " ")
				calls = append(calls, cmd)
				switch cmd {
				case mimeQuery:
					return tt.mime, tt.mimeErr
				case settingsQuery:
					return tt.settings, tt.settingsErr
				default:
					return "", nil
				}
			}
			ensureScheme(t.Context(), dir, slog.New(slog.NewTextHandler(io.Discard, nil)), run)
			want := slices.Clone(tt.wantQueries)
			if tt.wantRepair {
				want = append(want, "update-desktop-database "+filepath.Join(dir, "applications"),
					"xdg-mime default "+ID+" "+Scheme,
					"xdg-settings set default-url-scheme-handler mattermost "+ID)
			}
			if !slices.Equal(calls, want) {
				t.Errorf("commands = %q, want %q", calls, want)
			}
		})
	}
}
