#!/bin/sh
# Builds dist/phoneremote.exe (works from Linux, macOS or Windows with Go installed).
set -e
cd "$(dirname "$0")"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/phoneremote.exe .
ls -l dist/phoneremote.exe
