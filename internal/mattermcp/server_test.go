package mattermcp

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"matterqute/internal/mm"
	"matterqute/internal/mmfake"
)

func TestReadTools(t *testing.T) {
	fake := httptest.NewServer(mmfake.New(slog.New(slog.NewTextHandler(io.Discard, nil))))
	defer fake.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	mmSession, err := mm.Login(ctx, fake.URL, "alice", mmfake.Password, "")
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, ctx, New(fake.URL, mmSession.Token()))
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{"get_post", "list_channels", "list_teams", "read_channel", "read_thread", "search_posts", "whoami"}
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}

	var me account
	call(t, ctx, session, "whoami", nil, &me)
	if me.Username != "alice" || me.ID != mmSession.Me.Id {
		t.Fatalf("whoami = %+v", me)
	}
	var teams teamsResult
	call(t, ctx, session, "list_teams", nil, &teams)
	dev := slices.IndexFunc(teams.Teams, func(team team) bool { return team.Name == "dev" })
	if dev < 0 {
		t.Fatalf("dev not found in %+v", teams)
	}
	teamID := teams.Teams[dev].ID
	var channels channelsResult
	call(t, ctx, session, "list_channels", map[string]any{"team_id": teamID}, &channels)
	town := slices.IndexFunc(channels.Channels, func(ch channel) bool { return ch.Name == "town-square" })
	if town < 0 {
		t.Fatalf("town-square not found in %+v", channels)
	}
	channelID := channels.Channels[town].ID

	var page0, page1 postsResult
	call(t, ctx, session, "read_channel", map[string]any{"channel_id": channelID, "per_page": 1}, &page0)
	call(t, ctx, session, "read_channel", map[string]any{"channel_id": channelID, "per_page": 1, "page": 1}, &page1)
	if len(page0.Posts) != 1 || len(page1.Posts) != 1 || page0.Posts[0].ID == page1.Posts[0].ID {
		t.Fatalf("read_channel did not paginate: %+v / %+v", page0, page1)
	}

	var search postsResult
	call(t, ctx, session, "search_posts", map[string]any{"query": "nginx in:town-square", "team_id": teamID}, &search)
	reply := slices.IndexFunc(search.Posts, func(p post) bool {
		return strings.Contains(p.Message, "приложи туда логи nginx")
	})
	if reply < 0 || search.Posts[reply].RootID == "" {
		t.Fatalf("seeded reply not found in %+v", search)
	}
	var message post
	call(t, ctx, session, "get_post", map[string]any{"post_id": search.Posts[reply].ID}, &message)
	if message != search.Posts[reply] {
		t.Fatalf("get_post = %+v, want %+v", message, search.Posts[reply])
	}
	var thread threadResult
	call(t, ctx, session, "read_thread", map[string]any{"root_id": message.RootID, "per_page": 1}, &thread)
	if thread.Root.ID != message.RootID || len(thread.Replies) != 1 || thread.Replies[0].ID != message.ID || !thread.HasMore {
		t.Fatalf("read_thread = %+v", thread)
	}

	assertToolError(t, ctx, session, "read_channel", map[string]any{"channel_id": ".."}, "channel_id \"..\"")
	assertToolError(t, ctx, session, "read_channel", map[string]any{"channel_id": channelID, "per_page": 51}, "per_page 51")
	assertToolError(t, ctx, session, "read_channel", map[string]any{"channel_id": modelIDNotInFake}, "HTTP 403")
}

const modelIDNotInFake = "00000000000000000000000000"

func TestDoesNotFollowMattermostRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("followed redirect to a different server")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "BEARER fake-token" && got != "Bearer fake-token" {
			t.Error("missing or unexpected Authorization")
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer redirect.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	session := connect(t, ctx, New(redirect.URL, "fake-token"))
	assertToolError(t, ctx, session, "whoami", nil, "HTTP 302")
}

func TestServerURL(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"https://mm.example.org/chat/", "https://mm.example.org/chat"},
		{"http://127.0.0.1:8065/", "http://127.0.0.1:8065"},
		{"http://[::1]:8065", "http://[::1]:8065"},
		{"http://mm.example.org", ""},
		{"https://user:password@mm.example.org", ""},
		{"https://mm.example.org/?token=password", ""},
	} {
		got, err := ServerURL(tt.in)
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("ServerURL(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
		if err != nil && strings.Contains(err.Error(), "password") {
			t.Error("server URL validation error exposed credentials")
		}
	}
}

func connect(t *testing.T, ctx context.Context, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func call(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("%s: %+v", name, result.Content[0])
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%s: decode %s: %v", name, data, err)
	}
}

func assertToolError(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any, want string) {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if !result.IsError || len(result.Content) != 1 {
		t.Fatalf("%s: expected tool error, got %+v", name, result)
	}
	message, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(message.Text, want) {
		t.Fatalf("%s: error %+v, want %q", name, result.Content[0], want)
	}
}
