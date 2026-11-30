BIN     := bin/garage-log
PREFIX  ?= /usr/local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GOFLAGS := -trimpath

.PHONY: all build test vet fmt run clean install token uninstall

all: test build

build:
	CGO_ENABLED=0 go build $(GOFLAGS) -ldflags "-s -w -X main.version=$(VERSION)" -o $(BIN) ./cmd/garage-log

test:
	go vet ./...
	go test ./... -count=1

fmt:
	gofmt -l -w .

run: build
	GARAGE_TOKEN=$${GARAGE_TOKEN:-dev-token} ./$(BIN) -db $${GARAGE_DB:-garage.db}

clean:
	rm -rf bin

install: build
	install -D -m 0755 $(BIN) $(DESTDIR)$(PREFIX)/bin/garage-log
	install -D -m 0644 deploy/garage-log.service $(DESTDIR)/etc/systemd/system/garage-log.service
	install -D -m 0644 deploy/garage-log-backup.service $(DESTDIR)/etc/systemd/system/garage-log-backup.service
	install -D -m 0644 deploy/garage-log-backup.timer $(DESTDIR)/etc/systemd/system/garage-log-backup.timer
	install -d -m 0750 -o hermes -g hermes /etc/garage-log /var/backups/garage-log
	-test -f /etc/garage-log/garage.env || echo 'GARAGE_TOKEN_FILE=/etc/garage-log/token' > /etc/garage-log/garage.env
	-systemctl daemon-reload

token:
	install -d -m 0750 -g hermes /etc/garage-log
	test -s /etc/garage-log/token || (head -c 32 /dev/urandom | base64 | tr -d '\n' > /etc/garage-log/token)
	chown root:hermes /etc/garage-log/token
	chmod 0640 /etc/garage-log/token

uninstall:
	-systemctl disable --now garage-log garage-log-backup.timer
	rm -f $(PREFIX)/bin/garage-log /etc/systemd/system/garage-log.service \
	      /etc/systemd/system/garage-log-backup.service /etc/systemd/system/garage-log-backup.timer
	-systemctl daemon-reload
