# make build — бинарь ./matterqute с версией из git describe (в «О программе»).
# make install-mcp — установить matterqute-mcp в первый доступный для записи каталог PATH (или BINDIR).
# make release — следующий тег vX.Y.Z и push ветки с тегом: GitHub Actions
# соберёт сборки и создаст релиз (.github/workflows/release.yml, заметки —
# из заголовков коммитов). По умолчанию растёт патч; BUMP=minor или
# BUMP=major — минорная или мажорная; TAG=v1.2.3 — свой тег; YES=1 — без
# вопроса. Нужны чистое дерево и ветка main.
# make rerelease — снять последний тег (локально и на origin) и выпустить его
# заново на текущем коммите: сборка в Actions упала, тег есть, релиза нет.
# Если релиз на GitHub уже есть, файлы в нём заменятся, заметки останутся.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
LDFLAGS := -X matterqute/internal/ui.Version=$(VERSION)

BUMP ?= patch
LAST := $(or $(shell git tag --list 'v*' --sort=-v:refname | head -n 1),v0.0.0)
ifndef TAG
TAG := $(shell echo '$(LAST)' | awk -F. -v b='$(BUMP)' '{ sub(/^v/, "", $$1); \
	if (b == "major") { $$1++; $$2 = 0; $$3 = 0 } \
	else if (b == "minor") { $$2++; $$3 = 0 } \
	else if (b == "patch") { $$3++ } \
	else { print "BUMP=" b ": ожидается patch, minor или major" > "/dev/stderr"; exit 1 } \
	printf "v%d.%d.%d", $$1, $$2, $$3 }')
endif

.PHONY: build install-mcp test release rerelease check-tree

build:
	go build -ldflags "$(LDFLAGS)" -o matterqute ./cmd/matterqute

# Только абсолютные пути. Если каталог ещё не создан, проверяем ближайшего
# существующего родителя: например, в свежем HOME может не быть даже .local.
install-mcp: export BINDIR ?= $(shell set -f; IFS=:; for d in $$PATH; do \
	case "$$d" in (/*) ;; (*) continue ;; esac; \
	p=$$d; \
	while [ ! -e "$$p" ] && [ ! -L "$$p" ]; do p=$${p%/*}; p=$${p:-/}; done; \
	if [ -d "$$p" ] && [ -w "$$p" ] && [ -x "$$p" ]; then printf '%s\n' "$$d"; break; fi; \
done)
install-mcp:
	@test -n "$$BINDIR" || { echo "Нет доступного для записи каталога в PATH=$$PATH. Укажите BINDIR." >&2; exit 1; }
	CGO_ENABLED=0 go build -o matterqute-mcp ./cmd/matterqute-mcp
	@mkdir -p "$$BINDIR"
	@install -m 0755 matterqute-mcp "$$BINDIR/"
	@printf 'Установлен %s/matterqute-mcp\n' "$$BINDIR"

test:
	go test ./...

check-tree:
	@test "$$(git rev-parse --abbrev-ref HEAD)" = main || { echo "релиз только с main, сейчас $$(git rev-parse --abbrev-ref HEAD)"; exit 1; }
	@test -z "$$(git status --porcelain)" || { echo 'дерево не чистое:'; git status --short; exit 1; }

release: check-tree
	@test -n '$(TAG)' || { echo 'не вышло посчитать тег после $(LAST)'; exit 1; }
	@! git rev-parse -q --verify 'refs/tags/$(TAG)' >/dev/null || { echo 'тег $(TAG) уже есть'; exit 1; }
	@test -n "$$(git log --oneline '$(LAST)..HEAD' 2>/dev/null)" || { echo 'после $(LAST) нет новых коммитов'; exit 1; }
	@echo 'Релиз $(TAG) (после $(LAST)):'; git log --oneline '$(LAST)..HEAD'
	@test -n '$(YES)' || { printf 'Поставить тег $(TAG) и запушить? [y/N] '; read -r a; test "$$a" = y || { echo отмена; exit 1; }; }
	git tag -a '$(TAG)' -m '$(TAG)'
	git push origin HEAD '$(TAG)'
	@echo 'Сборка и релиз: https://github.com/dmitry-novozhilov/matterqute/actions'

rerelease: check-tree
	@test '$(LAST)' != v0.0.0 || { echo 'тегов v* нет'; exit 1; }
	@echo "Снять тег $(LAST) с $$(git rev-parse --short '$(LAST)^{commit}') и выпустить заново на $$(git rev-parse --short HEAD):"; git log --oneline '$(LAST)..HEAD'
	@test -n '$(YES)' || { printf 'Продолжить? [y/N] '; read -r a; test "$$a" = y || { echo отмена; exit 1; }; }
	git push origin ':refs/tags/$(LAST)' || echo 'на origin тега $(LAST) не было'
	git tag -d '$(LAST)'
	$(MAKE) release TAG='$(LAST)' YES=1
