package ui

import (
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mattermost/mattermost/server/public/model"

	"matterqute/internal/markdown"
	"matterqute/internal/store"
)

// threadsID — псевдо-канал «Треды» в сайдбаре (только при CRT).
const threadsID = "@threads"

// Роль данных элемента списка тредов: id корня.
const threadIDRole = int(qt.UserRole) + 2

func threadRowID(it *qt.QListWidgetItem) string {
	if it == nil {
		return ""
	}
	return tmp(it.Data(threadIDRole)).ToString()
}

// ThreadPanel — правая панель с открытым тредом.
type ThreadPanel struct {
	w           *qt.QWidget
	head        *header
	back        *qt.QToolButton // «к результатам поиска», когда тред открыли из них
	follow      *qt.QToolButton // подписаться на тред и отписаться (follow.go)
	detach      *qt.QToolButton // в отдельное окно и обратно (threadwindow.go)
	feed        *Feed
	progress    *threadProgress
	composer    *Composer
	unsubscribe func()
}

func NewThreadPanel(deps FeedDeps, onClose func()) *ThreadPanel {
	p := &ThreadPanel{w: qt.NewQWidget2()}
	p.head = newHeader("threadHeader", true, nil)
	p.head.close.OnClicked(onClose)
	p.feed = NewFeed(deps)
	p.progress = newThreadProgress()
	p.composer = NewComposer()
	p.composer.SetPlaceholder("Ответить в треде")

	lay := qt.NewQVBoxLayout(p.w)
	lay.SetContentsMargins(0, 0, 0, 0)
	lay.SetSpacing(0)
	lay.AddWidget(p.head.f.QWidget)
	lay.AddWidget2(p.feed.Widget(), 1)
	lay.AddWidget2(p.progress.w.QWidget, 1)
	lay.AddWidget(p.composer.Widget())
	p.w.SetVisible(false)
	p.unsubscribe = OnThemeChanged(p.restyle)
	p.restyle()
	return p
}

func (p *ThreadPanel) restyle() {
	p.head.close.SetIcon(icon("x", Pal().Tx2, 18))
	p.progress.restyle()
}

func (p *ThreadPanel) dispose() {
	p.unsubscribe()
	p.progress.stop()
	p.feed.dispose()
	p.composer.dispose()
}

func (p *ThreadPanel) showProgress(stage string, started time.Time) {
	p.feed.Widget().Hide()
	p.progress.show(stage, started)
}

func (p *ThreadPanel) hideProgress() {
	p.progress.w.Hide()
	p.feed.Widget().Show()
}

// threadView — открытый в панели тред.
type threadView struct {
	rootID       string
	channelID    string // известен после загрузки
	tl           *store.Timeline
	started      time.Time // время открытия, пока не показали сообщения; не сбрасывается при переподключении
	focus        string    // ответ, который надо подсветить после загрузки
	cancelLoad   context.CancelFunc
	networkError bool // запрос не дошёл; обрыв WebSocket может обнаружиться позже
}

func (t *threadView) cancelRequest() {
	if t.cancelLoad != nil {
		t.cancelLoad()
		t.cancelLoad = nil
	}
}

func (m *MainWindow) isThreadOpen(rootID string) bool {
	return m.thread != nil && m.thread.rootID == rootID
}

// Отметка не входит в документ. В ленте меняется только правое поле,
// а в списке тредов — ещё и фон строки.
func (m *MainWindow) updateThreadMarker() {
	vp := m.feed.view.Viewport()
	vp.Update2(vp.Width()-feedPadRight, 0, feedPadRight, vp.Height())
	m.threadsList.Viewport().Update()
}

// openThread показывает тред в правой панели и грузит его целиком.
func (m *MainWindow) openThread(rootID string) { m.openThreadAt(rootID, "") }

// openThreadAt — тред rootID с прокруткой к ответу focus и его подсветкой
// (переход по ссылке на сообщение). Загруженный ответ показываем сразу.
func (m *MainWindow) openThreadAt(rootID, focus string) {
	if t := m.thread; t != nil {
		if t.rootID == rootID && t.tl.Loaded && m.panel.w.IsVisible() && (focus == "" || m.panel.feed.Has(focus)) {
			if focus == "" {
				m.showThreadPanel()
				m.panel.composer.Focus()
			} else {
				m.panel.feed.Highlight(focus) // перерисовка поста — до прокрутки: она ставит курсор
				m.panel.feed.ScrollToPost(focus)
			}
			return
		}
		if t.rootID == rootID && !m.panel.progress.w.IsHidden() {
			if focus != "" {
				t.focus = focus
			}
			m.showThreadPanel()
			if t.cancelLoad == nil {
				m.loadThread(t, true) // пока ждём WebSocket, можно снова попробовать REST
			}
			return
		}
		t.cancelRequest()
	}
	t := &threadView{rootID: rootID, tl: &store.Timeline{}, started: time.Now(), focus: focus}
	m.thread = t
	m.updateThreadMarker()
	m.panel.head.set(nil, m.threadTitleHTML(t), "")
	m.updateFollowButton()
	m.updateThreadWindowTitle()
	m.panel.feed.Reset("")
	m.panel.feed.SetLinkTarget("")
	m.panel.feed.OnRetry = nil
	m.panel.composer.SetEnabled(false)
	m.panel.composer.SwitchTo(rootID)
	m.loadThread(t, true)
	m.showThreadPanel()
}

func (m *MainWindow) showThreadPanel() {
	m.panel.back.SetVisible(!m.threadDetached() && (m.search.query != "" || m.search.list != ""))
	if w := m.threadWin; w != nil {
		w.Show()
		w.Raise()
		w.ActivateWindow()
	} else {
		m.showRight(m.panel.w)
	}
}

func (m *MainWindow) threadLoadStage() string {
	switch {
	case m.online:
		return threadLoadingMessages
	case !m.banner.f.IsHidden():
		return threadReconnecting
	default:
		return threadConnecting
	}
}

// reloadThread — после восстановления связи: устаревший запрос отменяем,
// уже показанную ленту не прячем, окно не поднимаем и фокус не перехватываем.
func (m *MainWindow) reloadThread(t *threadView) {
	t.cancelRequest()
	nt := &threadView{rootID: t.rootID, channelID: t.channelID, tl: &store.Timeline{}, started: t.started, focus: t.focus}
	m.thread = nt
	m.loadThread(nt, false)
}

// loadThread грузит тред t целиком и показывает его в панели. Поле ответа
// получает фокус только после явного открытия и если пользователь не ушёл
// заниматься чем-то ещё, пока шёл запрос.
func (m *MainWindow) loadThread(t *threadView, focusField bool) {
	if !t.started.IsZero() {
		m.panel.showProgress(m.threadLoadStage(), t.started)
	}
	rootID := t.rootID
	crt := m.st.CRT()
	inputAt := lastInput
	ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
	t.cancelLoad = cancel
	t.networkError = false
	go func() {
		list, resp, err := m.s.Client.GetPostThread(ctx, rootID, "", crt)
		timedOut := ctx.Err() == context.DeadlineExceeded
		if err == nil && list == nil {
			err = errors.New("empty thread response")
		}
		m.ui(func() {
			if m.thread != t {
				return
			}
			if err != nil {
				t.cancelRequest()
				t.networkError = timedOut || offline(resp, err)
				wrapped := fmt.Errorf("load thread %s: %w", rootID, err)
				if t.networkError && !m.online && !t.started.IsZero() {
					m.log.Warn("load thread", "err", wrapped)
					m.panel.showProgress(m.threadLoadStage(), t.started)
					return // OnConnected перезапустит загрузку
				}
				m.fail("load thread", wrapped)
				detail := err.Error()
				switch {
				case timedOut:
					detail = "Сервер не ответил вовремя."
				case t.networkError:
					detail = "Сервер недоступен."
				}
				m.panel.hideProgress()
				m.panel.feed.Error(detail)
				m.panel.feed.OnRetry = func() { m.openThreadAt(rootID, t.focus) }
				return
			}
			posts := store.PostsOf(list)
			slices.SortFunc(posts, func(a, b *model.Post) int { return int(a.CreateAt - b.CreateAt) })
			missing := m.st.MissingUsers(postAuthors(posts))
			if len(missing) > 0 && m.online && !t.started.IsZero() {
				m.panel.showProgress(threadLoadingProfiles, t.started)
			}
			m.withMissingUsers(ctx, missing, func() {
				if m.thread != t {
					return
				}
				t.cancelRequest()
				t.started = time.Time{}
				t.tl.Prepend(posts, false)
				t.tl.Loaded = true
				if root := t.tl.Get(rootID); root != nil {
					t.channelID = root.ChannelId
				}
				m.panel.head.set(nil, m.threadTitleHTML(t), "")
				m.updateThreadWindowTitle()
				m.updateFollowButton()
				archived := m.st.Archived(t.channelID)
				m.panel.feed.ReadOnly = archived
				m.panel.composer.SetArchived(archived)
				m.panel.hideProgress()
				m.panel.feed.OnRetry = nil
				m.panel.feed.SetPosts(t.tl.Posts, false)
				m.requeueIn(m.panel.feed, t.channelID, rootID)
				m.panel.composer.SetEnabled(t.channelID != "")
				if focusField && inputAt == lastInput {
					m.panel.composer.Focus()
				}
				m.updateScheduledNotes()
				m.updateTypingNotes()
				focus := t.focus
				t.focus = ""
				if focus != "" && m.panel.feed.Has(focus) {
					m.panel.feed.Highlight(focus) // перерисовка поста — до прокрутки: она ставит курсор
					m.panel.feed.ScrollToPost(focus)
				}
				if m.st.CRT() && t.channelID != "" {
					delete(m.manualUnread, rootID) // открыли тред — прочитан
					m.markThreadRead(rootID, t.channelID)
				}
			})
		})
	}()
}

// threadTitleHTML — «Тред · # Town Square» в шапке панели.
func (m *MainWindow) threadTitleHTML(t *threadView) string {
	s := "Тред"
	if ch := m.st.Channel(t.channelID); ch != nil {
		s += fmt.Sprintf(` <span style="font-size:13px;font-weight:400;color:%s">· %s</span>`, Pal().Tx2, html.EscapeString(channelPrefix(ch)+m.st.Title(ch)))
	}
	return s
}

func (m *MainWindow) closeThread() {
	if w := m.threadWin; w != nil { // отстёгнут — окно прочь, панель на место
		m.attachThread()
		w.Close()
	}
	if t := m.thread; t != nil {
		t.cancelRequest()
	}
	m.thread = nil
	m.updateThreadMarker()
	m.panel.w.SetVisible(false)
	m.panel.feed.SetLinkTarget("")
	m.panel.hideProgress()
	m.panel.feed.OnRetry = nil
	m.updateScheduledNotes()
	m.updateTypingNotes()
}

func (m *MainWindow) sendReply(text string, fileIDs []string, _ string, d *draft) {
	t := m.thread
	if t == nil || t.channelID == "" {
		m.panel.composer.Restore(d)
		return
	}
	p := m.newPost(&model.Post{ChannelId: t.channelID, RootId: t.rootID, Message: text, FileIds: fileIDs})
	m.createPost(p, func() {}, func(err error) {
		m.fail("send reply", fmt.Errorf("reply to thread %s: %w", t.rootID, err))
		m.panel.composer.Restore(d)
	})
}

// applyToThread кладёт пост в открытый тред, если он оттуда.
func (m *MainWindow) applyToThread(p *model.Post) {
	t := m.thread
	if t == nil || threadRoot(p) != t.rootID {
		return
	}
	// Пока тред грузится, пост ляжет в tl и сольётся с ответом сервера.
	t.tl.Upsert(p)
	if !t.tl.Loaded {
		return
	}
	m.withUsers([]string{p.UserId}, func() {
		if m.thread == t {
			m.panel.feed.Upsert(p)
		}
	})
	if m.st.CRT() && p.UserId != m.s.Me.Id && m.threadOnScreen() && !m.manualUnread[t.rootID] {
		m.markThreadRead(t.rootID, p.ChannelId)
	}
}

// markThreadRead отмечает тред прочитанным локально и на сервере (CRT).
func (m *MainWindow) markThreadRead(rootID, channelID string) {
	if m.st.ApplyThreadRead(rootID, 0, 0) {
		m.refreshThreads()
	}
	team := m.st.TeamFor(channelID)
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		_, _, err := m.s.Client.UpdateThreadReadForUser(ctx, m.s.Me.Id, team, rootID, model.GetMillis())
		if err != nil {
			m.log.Warn("mark thread read", "thread", rootID, "team", team, "err", err)
		}
	}()
}

// Реакции

func (m *MainWindow) toggleReaction(p *model.Post, name string) {
	r := &model.Reaction{UserId: m.s.Me.Id, PostId: p.Id, EmojiName: name, ChannelId: p.ChannelId}
	remove := HasReaction(p, m.s.Me.Id, name)
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
		defer cancel()
		var err error
		if remove {
			_, err = m.s.Client.DeleteReaction(ctx, r)
		} else {
			_, _, err = m.s.Client.SaveReaction(ctx, r)
		}
		m.ui(func() {
			if err != nil {
				m.fail("reaction", fmt.Errorf("reaction :%s: on post %s: %w", name, p.Id, err))
				return
			}
			// То же придёт по WebSocket; повтор ничего не изменит.
			m.applyReaction(p.ChannelId, r, !remove)
			if !remove {
				m.useEmoji(name)
			}
		})
	}()
}

func (m *MainWindow) applyReaction(channelID string, r *model.Reaction, added bool) {
	if p, _ := m.st.ApplyReaction(channelID, r, added); p != nil {
		if f := m.feedWith(channelID, p.Id); f != nil {
			m.withUsers([]string{r.UserId}, func() { f.Upsert(p) })
		}
	}
	if t := m.thread; t != nil {
		if p := t.tl.Get(r.PostId); p != nil {
			store.WithReaction(p, r, added)
			if t.tl.Loaded {
				m.withUsers([]string{r.UserId}, func() {
					if m.thread == t {
						m.panel.feed.Upsert(p)
					}
				})
			}
		}
	}
}

// Список тредов (CRT)

func (m *MainWindow) showThreads() {
	m.current = threadsID
	m.center.SetCurrentWidget(m.threadsPage)
	m.refreshHeader()
	m.refreshThreads()
	if m.OnChannelOpened != nil {
		m.OnChannelOpened(threadsID)
	}
}

// setupThreadsList — список тредов (QListWidget#threads). Отмечаем только
// открытый тред: текущая строка Qt может с ним не совпадать.
func (m *MainWindow) setupThreadsList() {
	l := m.threadsList
	setName(l.QObject, "threads")
	l.SetFrameShape(qt.QFrame__NoFrame)
	l.SetSelectionMode(qt.QAbstractItemView__NoSelection)
	l.SetUniformItemSizes(true)
	l.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	d := qt.NewQStyledItemDelegate2(l.QObject)
	d.OnPaint(func(super func(*qt.QPainter, *qt.QStyleOptionViewItem, *qt.QModelIndex), p *qt.QPainter, opt *qt.QStyleOptionViewItem, idx *qt.QModelIndex) {
		t := m.st.Thread(threadRowID(l.ItemFromIndex(idx)))
		open := t != nil && m.isThreadOpen(t.PostId)
		if t != nil && m.chatBackground.enabled() {
			m.paintThreadBackdrop(p, opt, idx.Row(), t.Post)
		} else {
			noFocusFrame(opt)
			if open {
				opt.SetState(opt.State() | qt.QStyle__State_Selected) // фон из QSS
			}
			super(p, opt, idx)
		}
		m.paintThreadRow(p, opt, t)
		if open {
			r := tmp(opt.Rect())
			paintThreadMarker(p, r.X()+r.Width(), r.Y(), r.Height())
		}
	})
	d.OnSizeHint(func(super func(*qt.QStyleOptionViewItem, *qt.QModelIndex) *qt.QSize, opt *qt.QStyleOptionViewItem, idx *qt.QModelIndex) *qt.QSize {
		return tmp(qt.NewQSize2(tmp(opt.Rect()).Width(), m.threadRow.height())) // Qt копирует ответ
	})
	l.SetItemDelegate(d.QAbstractItemDelegate)
	l.OnMousePressEvent(func(super func(*qt.QMouseEvent), e *qt.QMouseEvent) {
		// itemClicked приходит при отпускании. Если за это время список
		// перестроился (например, пришёл ответ), Qt теряет нажатую строку.
		// Берём id и открываем тред сразу по нажатию левой кнопки.
		id := ""
		if e.Button() == qt.LeftButton {
			pos := tmp(e.Position())
			id = threadRowID(l.ItemAt(tmp(pos.ToPoint())))
		}
		super(e)
		if id != "" {
			m.log.Debug("open thread from list", "thread", id)
			m.openThread(id)
		}
	})
	l.SetContextMenuPolicy(qt.CustomContextMenu)
	l.OnCustomContextMenuRequested(m.threadsListMenu)
}

// refreshThreads перерисовывает пункт «Треды» в сайдбаре и, если открыт, список.
func (m *MainWindow) refreshThreads() {
	m.refreshItem(threadsID)
	m.updateFollowButton()
	if m.current != threadsID {
		return
	}
	l := m.threadsList
	threads := m.st.Threads()
	// Метаданные строк (прочитано, профиль автора) делегат берёт из store.
	// Если состав и порядок не поменялись, достаточно обновить отрисовку.
	if len(threads) > 0 && len(threads) == l.Count() {
		sameOrder := true
		for i, t := range threads {
			if threadRowID(l.Item(i)) != t.PostId {
				sameOrder = false
				break
			}
		}
		if sameOrder {
			l.Viewport().Update()
			return
		}
	}
	current := threadRowID(l.CurrentItem())
	l.Clear()
	if len(threads) == 0 {
		it := qt.NewQListWidgetItem()
		it.SetFlags(qt.NoItemFlags)
		l.AddItemWithItem(it)
		return
	}
	for _, t := range threads {
		it := qt.NewQListWidgetItem()
		it.SetData(threadIDRole, tmp(qt.NewQVariant11(t.PostId)))
		l.AddItemWithItem(it)
		if t.PostId == current {
			l.SetCurrentItem(it)
		}
	}
}

// paintThreadMarker — в правом поле сообщения или строки списка, остриём
// к панели треда. На коротком сообщении оставляем место для концов линии.
func paintThreadMarker(p *qt.QPainter, right, top, height int) {
	half := min(28, height/2-2)
	if half <= 0 {
		return
	}
	mid := top + height/2
	path := tmp(qt.NewQPainterPath())
	path.MoveTo2(float64(right-12), float64(mid-half))
	path.LineTo2(float64(right-4), float64(mid))
	path.LineTo2(float64(right-12), float64(mid+half))
	pen := qpen(Pal().Acc, 3)
	pen.SetCapStyle(qt.RoundCap)
	pen.SetJoinStyle(qt.RoundJoin)
	p.Save()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	p.StrokePath(path, pen)
	p.Restore()
}

// threadMeta — третья строка треда в списке: «N ответов · последний ЧЧ:ММ»,
// у непрочитанного впереди — сколько новых: «2 новых · 7 ответов · …».
func threadMeta(t *model.ThreadResponse) string {
	meta := pluralReplies(t.ReplyCount) + " · последний " + time.UnixMilli(t.LastReplyAt).Format("15:04")
	if t.UnreadReplies > 0 {
		meta = plural(t.UnreadReplies, "новый", "новых", "новых") + " · " + meta
	}
	return meta
}

// Три строки: канал с автором и временем, начало сообщения, счётчики.
// Высота общая для всего списка: в превью могут быть и код, и эмодзи.
type threadRowLayout struct {
	small, clock, badge *qt.QFont
	headH, textH, metaH int
}

const threadPadY = 10

func (l threadRowLayout) height() int {
	return 2*threadPadY + l.headH + l.textH + l.metaH
}

func (m *MainWindow) layoutThreads() {
	l := &m.threadRow
	l.small = font(style.fonts.Feed, feedPx(12), qt.QFont__Normal)
	l.clock = font(style.fonts.Mono, style.fonts.Mono.Size-1, qt.QFont__Normal)
	l.badge = font(style.fonts.Feed, feedPx(11), qt.QFont__DemiBold)
	height := func(f *qt.QFont) int { return tmp(qt.NewQFontMetrics(f)).Height() }
	small := height(l.small)
	l.headH = max(18, small, height(l.clock))
	l.textH = max(22, style.emojiSize, height(feedFont()), height(font(style.fonts.Mono, style.fonts.Mono.Size, qt.QFont__Normal))) + 2
	l.metaH = max(18, small, height(l.badge)+4)
	m.threadsList.DoItemsLayout()
	m.threadsList.Viewport().Update()
}

func (m *MainWindow) paintThreadRow(p *qt.QPainter, opt *qt.QStyleOptionViewItem, t *model.ThreadResponse) {
	pal := Pal()
	r := tmp(opt.Rect())
	const padLeft, padRight = 16, 22 // справа оставляем место для отметки открытого треда
	x, y, w := r.X()+padLeft, r.Y(), r.Width()-padLeft-padRight
	text := func(s string, x, y, width, h int, f *qt.QFont, color string, align qt.AlignmentFlag) int {
		fm := tmp(qt.NewQFontMetrics(f))
		s = fm.ElidedText(s, qt.ElideRight, width)
		p.SetFont(f)
		p.SetPen(qcolor(color))
		p.DrawText7(x, y, width, h, int(align|qt.AlignVCenter), s)
		return fm.HorizontalAdvance(s)
	}
	if t == nil {
		text("Тредов пока нет", r.X(), y, r.Width(), r.Height(), feedFont(), pal.Tx2, qt.AlignHCenter)
		return
	}
	unread := t.UnreadReplies > 0 || t.UnreadMentions > 0
	l := m.threadRow
	y += threadPadY

	head, msg := "", ""
	if root := t.Post; root != nil {
		if ch := m.st.Channel(root.ChannelId); ch != nil {
			head = channelPrefix(ch) + m.st.Title(ch) + " · "
		}
		if in, ok := store.PostIntegration(root); ok && in.Name != "" {
			head += in.Name
		} else {
			head += m.st.Name(root.UserId)
		}
		msg = markdown.PreviewLine(root.Message, markdown.Options{Me: m.s.Me.Username, Palette: pal, EmojiSize: style.emojiSize})
	}
	timeW := text(time.UnixMilli(t.LastReplyAt).Format("15:04"), x, y, w, l.headH, l.clock, pal.Tx2, qt.AlignRight)
	text(head, x, y, w-timeW-8, l.headH, l.small, pal.Tx2, qt.AlignLeft)
	y += l.headH
	weight := qt.QFont__Normal
	if unread {
		weight = qt.QFont__DemiBold
	}
	drawRichLine(p, msg, x, y, w, l.textH, weight)
	y += l.textH

	meta, metaColor := threadMeta(t), pal.Tx2
	mx := x
	if unread {
		metaColor = pal.Acc
		p.Save()
		p.SetRenderHint(qt.QPainter__Antialiasing)
		p.SetPenWithStyle(qt.NoPen)
		p.SetBrush(qbrush(pal.Acc))
		p.DrawEllipse2(mx, y+l.metaH/2-3, 6, 6)
		p.Restore()
		mx += 12
	}
	right := x + w
	if t.UnreadMentions > 0 {
		badge := fmt.Sprintf("@ %d", t.UnreadMentions)
		bw := tmp(qt.NewQFontMetrics(l.badge)).HorizontalAdvance(badge) + 14
		p.Save()
		p.SetRenderHint(qt.QPainter__Antialiasing)
		p.SetPenWithStyle(qt.NoPen)
		p.SetBrush(qbrush(pal.Acc))
		radius := float64(l.metaH) / 2
		p.DrawRoundedRect(tmp(qt.NewQRectF4(float64(right-bw), float64(y), float64(bw), float64(l.metaH))), radius, radius)
		p.SetFont(l.badge)
		p.SetPen(qcolor(pal.OnAcc))
		p.DrawText7(right-bw, y, bw, l.metaH, int(qt.AlignCenter), badge)
		p.Restore()
		right -= bw + 8
	}
	text(meta, mx, y, right-mx, l.metaH, l.small, metaColor, qt.AlignLeft)
}

func firstLine(s string, n int) string {
	s, _, cut := strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	} else if cut {
		return s + " …"
	}
	return s
}

// drawRichLine — строка rich (HTML с оформлением — жирный, код, ссылки,
// эмодзи) в прямоугольнике x, y, w×h, по вертикали по центру. Цвет текста —
// из палитры приложения.
func drawRichLine(p *qt.QPainter, rich string, x, y, w, h int, weight qt.QFont__Weight) {
	if rich == "" {
		return
	}
	doc := richLineDoc(rich, w, weight)
	defer doc.Delete()
	p.Save()
	p.Translate2(float64(x), float64(y)+(float64(h)-doc.Size().Height())/2)
	doc.DrawContents2(p, tmp(qt.NewQRectF4(0, 0, float64(w), float64(h))))
	p.Restore()
}

// richLineDoc — документ из rich в одну строку не шире w: не влезает —
// обрезан с «…» (оформление до обреза остаётся).
func richLineDoc(rich string, w int, weight qt.QFont__Weight) *qt.QTextDocument {
	f := font(style.fonts.Feed, style.fonts.Feed.Size, weight)
	doc := qt.NewQTextDocument()
	doc.SetDefaultFont(f)
	doc.SetDocumentMargin(0)
	doc.SetDefaultStyleSheet(fmt.Sprintf("a { color: %s; text-decoration: none; }", Pal().Acc))
	opt := doc.DefaultTextOption()
	opt.SetWrapMode(qt.QTextOption__NoWrap)
	doc.SetDefaultTextOption(opt)
	doc.SetHtml(scaleFonts(rich))
	if doc.IdealWidth() <= float64(w) {
		return doc
	}
	const ell = "…"
	at := float64(w - tmp(qt.NewQFontMetrics(f)).HorizontalAdvance(ell))
	pos := doc.DocumentLayout().HitTest(tmp(qt.NewQPointF3(at, doc.Size().Height()/2)), qt.FuzzyHit)
	cur := qt.NewQTextCursor2(doc)
	defer free(cur)
	for ; pos > 0; pos-- {
		cur.SetPosition(pos)
		cur.MovePosition2(qt.QTextCursor__End, qt.QTextCursor__KeepAnchor)
		cur.InsertText(ell)
		if doc.IdealWidth() <= float64(w) {
			break
		}
	}
	return doc
}

// threadPostAuthors — авторы корней тредов, чтобы показать их имена.
func threadPostAuthors(ts []*model.ThreadResponse) []string {
	var ids []string
	for _, t := range ts {
		if t.Post != nil {
			ids = append(ids, t.Post.UserId)
		}
	}
	return ids
}

// noFocusFrame — строку без рамки фокуса: после щелчка список в фокусе, и
// стиль обводил выбранную строку прямоугольником внутри фона выделения.
func noFocusFrame(opt *qt.QStyleOptionViewItem) {
	opt.SetState(opt.State() &^ qt.QStyle__State_HasFocus)
}
