# Development shortcuts.
#
# SIGNING names the local code-signing identity, so every build carries the
# same designated requirement and macOS keeps Screen Recording (and
# Accessibility) granted. `mygo build` reads macos.signingIdentity from
# mygo.json; `mygo dev` does not look for a self-signed certificate, so it is
# passed -sign here. Without the certificate, run
# `make dev SIGNING=-` / `make build SIGNING=-` to fall back to ad hoc signing,
# which asks for the permissions again after every build.
SIGNING ?= Snipaste Dev

.PHONY: run dev build test vet qa permission-reset signing-identity

run:
	go run ./cmd/snipaste

dev:
	go tool mygo dev -sign "$(SIGNING)"

build:
	go tool mygo build -sign "$(SIGNING)"

test:
	go test ./...

vet:
	go tool mygo vet .

qa:
	python3 scripts/qa_p1.py

# Drop the app's stale Screen Recording entry, then launch it once to grant
# again. Use it after switching signing identities or copies of the app.
permission-reset:
	tccutil reset ScreenCapture dev.snipaste.mygo.app

signing-identity:
	security find-identity -p codesigning
