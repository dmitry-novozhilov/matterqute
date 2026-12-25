package ui

import (
	"context"
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
)

// readVisibleThread — открыли тред, вернулись в его окно или увидели новый ответ.
func (m *MainWindow) readVisibleThread() {
	t := m.thread
	if t == nil || !t.tl.Loaded || t.channelID == "" || t.lastReplyAt == 0 ||
		!m.st.CRT() || m.manualUnread[t.rootID] || !m.threadOnScreen() {
		return
	}
	th := m.st.Thread(t.rootID)
	if th != nil && th.LastReplyAt > t.lastReplyAt {
		return // список уже знает об ответе, которого ещё нет в панели
	}
	unread := th != nil && (th.UnreadReplies > 0 || th.UnreadMentions > 0)
	if t.readThrough == t.lastReplyAt && !unread {
		return
	}
	t.readThrough = t.lastReplyAt
	if unread {
		m.st.ApplyThreadRead(t.rootID, 0, 0)
		m.refreshThreads()
	}
	// Часы клиента могут отставать. Mattermost считает ответы строго после
	// границы, а упоминания — включая саму границу.
	m.saveThreadRead(t.rootID, t.channelID, threadRead{at: t.readThrough + 1})
}

// thread_updated и список подписок могут не учитывать уже отправленную
// отметку. Оставляем новые данные треда, но не возвращаем старые счётчики.
func (m *MainWindow) keepThreadRead(th *model.ThreadResponse) {
	t := m.thread
	if th != nil && t != nil && th.PostId == t.rootID && !m.manualUnread[t.rootID] &&
		t.readThrough != 0 && th.LastReplyAt <= t.readThrough {
		th.UnreadReplies, th.UnreadMentions = 0, 0
	}
}

// Подтверждение по WebSocket может запоздать даже относительно следующего
// HTTP-ответа. Старую отметку от другого клиента, наоборот, надо принять:
// там могли специально пометить ответ непрочитанным.
func (m *MainWindow) threadReadChanged(id string, at, replies, mentions int64) {
	if t := m.thread; t != nil && t.rootID == id {
		unread := replies > 0 || mentions > 0
		if t.readAcks[at] {
			delete(t.readAcks, at)
			// Нули уже выставили сами. Повторно можно стереть счётчик
			// ответа, пришедшего после ухода из окна.
			if !unread || at <= t.readThrough || m.manualUnread[id] {
				return
			}
		} else if unread && at <= t.readThrough {
			t.readThrough = 0
		}
	}
	if m.st.ApplyThreadRead(id, replies, mentions) {
		m.refreshThreads()
	}
}

func (m *MainWindow) markThreadUnread(p *model.Post) {
	m.manualUnread[p.RootId] = true // не отмечать прочитанным и пока запрос в пути
	m.saveThreadRead(p.RootId, p.ChannelId, threadRead{unreadFrom: p.Id})
}

type threadRead struct {
	at         int64  // прочитано до этой отметки времени
	unreadFrom string // или «Пометить непрочитанным» с этого ответа
}

// Сервер берёт последнюю пришедшую отметку, даже если она старше прежней.
// По одному запросу на тред; из накопившихся за это время нужен только последний.
func (m *MainWindow) saveThreadRead(rootID, channelID string, mark threadRead) {
	_, busy := m.threadReads[rootID]
	m.threadReads[rootID] = mark
	if busy {
		return
	}
	if t := m.thread; t != nil && t.rootID == rootID && mark.at != 0 {
		if t.readAcks == nil {
			t.readAcks = make(map[int64]bool)
		}
		t.readAcks[mark.at] = true
	}
	team := m.st.TeamFor(channelID)
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		var th *model.ThreadResponse
		var err error
		if mark.unreadFrom != "" {
			th, _, err = m.s.Client.SetThreadUnreadByPostId(ctx, m.s.Me.Id, team, rootID, mark.unreadFrom)
		} else {
			_, _, err = m.s.Client.UpdateThreadReadForUser(ctx, m.s.Me.Id, team, rootID, mark.at)
		}
		m.ui(func() {
			if err != nil && m.isThreadOpen(rootID) {
				delete(m.thread.readAcks, mark.at)
			}
			next := m.threadReads[rootID]
			delete(m.threadReads, rootID)
			if next != mark {
				m.saveThreadRead(rootID, channelID, next)
				return
			}
			if mark.unreadFrom != "" {
				if err != nil {
					delete(m.manualUnread, rootID)
					m.fail("mark thread unread", fmt.Errorf("mark thread %s unread from post %s: %w", rootID, mark.unreadFrom, err))
					return
				}
				m.st.ApplyThread(th)
				m.refreshThreads()
			} else if err != nil {
				m.log.Warn("mark thread read", "thread", rootID, "team", team, "err", err)
				if m.isThreadOpen(rootID) {
					m.thread.readThrough = 0 // при возврате в окно попробуем ещё раз
				}
			}
		})
	}()
}
