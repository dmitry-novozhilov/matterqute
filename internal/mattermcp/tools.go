package mattermcp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

type tools struct {
	client *model.Client4
}

type account struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

func (t tools) whoami(ctx context.Context, _ struct{}) (account, error) {
	user, resp, err := t.client.GetMe(ctx, "")
	if err != nil {
		return account{}, requestError("get current user", resp, err)
	}
	return account{ID: user.Id, Username: user.Username}, nil
}

type team struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

type teamsResult struct {
	Teams []team `json:"teams"`
}

func (t tools) listTeams(ctx context.Context, _ struct{}) (teamsResult, error) {
	me, err := t.whoami(ctx, struct{}{})
	if err != nil {
		return teamsResult{}, err
	}
	teams, resp, err := t.client.GetTeamsForUser(ctx, me.ID, "")
	if err != nil {
		return teamsResult{}, requestError("list teams", resp, err)
	}
	out := make([]team, 0, len(teams))
	for _, tm := range teams {
		out = append(out, team{ID: tm.Id, Name: tm.Name, DisplayName: tm.DisplayName})
	}
	return teamsResult{Teams: out}, nil
}

type channel struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	DisplayName string            `json:"display_name"`
	Type        model.ChannelType `json:"type"`
}

type channelsInput struct {
	TeamID string `json:"team_id" jsonschema:"Team ID from list_teams."`
}

type channelsResult struct {
	Channels []channel `json:"channels"`
}

func (t tools) listChannels(ctx context.Context, in channelsInput) (channelsResult, error) {
	if err := validateID("team_id", in.TeamID); err != nil {
		return channelsResult{}, err
	}
	me, err := t.whoami(ctx, struct{}{})
	if err != nil {
		return channelsResult{}, err
	}
	channels, resp, err := t.client.GetChannelsForTeamForUser(ctx, in.TeamID, me.ID, false, "")
	if err != nil {
		return channelsResult{}, requestError("list channels for team "+in.TeamID, resp, err)
	}
	out := make([]channel, 0, len(channels))
	for _, ch := range channels {
		out = append(out, channel{ID: ch.Id, Name: ch.Name, DisplayName: ch.DisplayName, Type: ch.Type})
	}
	return channelsResult{Channels: out}, nil
}

type post struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	UserID    string `json:"user_id"`
	RootID    string `json:"root_id,omitempty"`
	CreatedAt string `json:"created_at"`
	Message   string `json:"message"`
	Truncated bool   `json:"truncated,omitempty"`
}

func postView(p *model.Post) post {
	message := clip(p.Message, 4000)
	return post{
		ID: p.Id, ChannelID: p.ChannelId, UserID: p.UserId, RootID: p.RootId,
		CreatedAt: time.UnixMilli(p.CreateAt).Format(time.DateTime),
		Message:   message, Truncated: message != p.Message,
	}
}

type paging struct {
	Page    int `json:"page,omitempty" jsonschema:"Zero-based page number. Defaults to 0."`
	PerPage int `json:"per_page,omitempty" jsonschema:"Page size from 1 to 50. Defaults to 20."`
}

func (p paging) size() (int, error) {
	if p.Page < 0 || p.Page > 10000 {
		return 0, fmt.Errorf("page %d: expected 0–10000", p.Page)
	}
	if p.PerPage < 0 || p.PerPage > 50 {
		return 0, fmt.Errorf("per_page %d: expected 1–50 or 0 for default", p.PerPage)
	}
	if p.PerPage == 0 {
		return 20, nil
	}
	return p.PerPage, nil
}

type postsResult struct {
	Posts []post `json:"posts"`
}

func postViews(posts []*model.Post, limit int) postsResult {
	out := make([]post, 0, min(len(posts), limit))
	for _, p := range posts {
		if p == nil || p.DeleteAt != 0 {
			continue
		}
		out = append(out, postView(p))
		if len(out) == limit {
			break
		}
	}
	return postsResult{Posts: out}
}

type channelInput struct {
	ChannelID string `json:"channel_id" jsonschema:"Channel ID from list_channels or search_posts."`
	paging
}

func (t tools) readChannel(ctx context.Context, in channelInput) (postsResult, error) {
	if err := validateID("channel_id", in.ChannelID); err != nil {
		return postsResult{}, err
	}
	size, err := in.size()
	if err != nil {
		return postsResult{}, err
	}
	list, resp, err := t.client.GetPostsForChannel(ctx, in.ChannelID, in.Page, size, "", false, false)
	if err != nil {
		return postsResult{}, requestError("read channel "+in.ChannelID, resp, err)
	}
	return postViews(list.ToSlice(), size), nil
}

type postInput struct {
	PostID string `json:"post_id" jsonschema:"Message ID (last part of a Mattermost /pl/ link)."`
}

func (t tools) getPost(ctx context.Context, in postInput) (post, error) {
	if err := validateID("post_id", in.PostID); err != nil {
		return post{}, err
	}
	p, resp, err := t.client.GetPost(ctx, in.PostID, "")
	if err != nil {
		return post{}, requestError("get post "+in.PostID, resp, err)
	}
	if p.DeleteAt != 0 {
		return post{}, fmt.Errorf("post %s is deleted", in.PostID)
	}
	view := postView(p)
	// По одному ID можно прочитать сообщение целиком, если оно было обрезано в списке.
	view.Message, view.Truncated = p.Message, false
	return view, nil
}

type threadInput struct {
	RootID string `json:"root_id" jsonschema:"Original message ID; replies include it as root_id."`
	paging
}

type threadResult struct {
	Root    post   `json:"root"`
	Replies []post `json:"replies"`
	HasMore bool   `json:"has_more"`
}

func (t tools) readThread(ctx context.Context, in threadInput) (threadResult, error) {
	if err := validateID("root_id", in.RootID); err != nil {
		return threadResult{}, err
	}
	size, err := in.size()
	if err != nil {
		return threadResult{}, err
	}
	list, resp, err := t.client.GetPostThread(ctx, in.RootID, "", false)
	if err != nil {
		return threadResult{}, requestError("read thread "+in.RootID, resp, err)
	}
	root := list.Posts[in.RootID]
	if root == nil || root.RootId != "" || root.DeleteAt != 0 {
		return threadResult{}, fmt.Errorf("root_id %s: expected an accessible original message, not a reply", in.RootID)
	}
	replies := slices.DeleteFunc(list.ToSlice(), func(p *model.Post) bool {
		return p == nil || p.RootId != root.Id || p.DeleteAt != 0
	})
	start := min(in.Page*size, len(replies))
	end := min(start+size, len(replies))
	return threadResult{
		Root: postView(root), Replies: postViews(replies[start:end], size).Posts, HasMore: end < len(replies),
	}, nil
}

type searchInput struct {
	Query  string `json:"query" jsonschema:"Mattermost search terms and optional filters."`
	TeamID string `json:"team_id,omitempty" jsonschema:"Optional team ID; omit to search across teams."`
	paging
}

func (t tools) searchPosts(ctx context.Context, in searchInput) (postsResult, error) {
	if in.TeamID != "" {
		if err := validateID("team_id", in.TeamID); err != nil {
			return postsResult{}, err
		}
	}
	if strings.TrimSpace(in.Query) == "" || len(in.Query) > 4000 {
		return postsResult{}, fmt.Errorf("query %q: expected non-blank search terms up to 4000 bytes", clip(in.Query, 200))
	}
	size, err := in.size()
	if err != nil {
		return postsResult{}, err
	}
	_, offset := time.Now().Zone()
	list, resp, err := t.client.SearchPostsWithParams(ctx, in.TeamID, &model.SearchParameter{
		Terms: &in.Query, Page: &in.Page, PerPage: &size, TimeZoneOffset: &offset,
	})
	if err != nil {
		return postsResult{}, requestError("search posts", resp, err)
	}
	return postViews(list.ToSlice(), size), nil
}

func validateID(name, value string) error {
	if !model.IsValidId(value) {
		return fmt.Errorf("%s %q: expected a 26-character Mattermost ID", name, clip(value, 200))
	}
	return nil
}

func clip(s string, maxRunes int) string {
	for i := range s {
		if maxRunes == 0 {
			return s[:i] + "…"
		}
		maxRunes--
	}
	return s
}
