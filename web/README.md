# Web frontend

The Vue 3 + TypeScript + Vite application is in `src/`. Build production assets
before compiling the server binary:

```sh
cd web
npm ci
npm run build
cd ..
go build -o bin/subforge ./cmd/subforge
```

Vite writes to `web/dist`; `stage-build.mjs` replaces `internal/webui/dist`
with that complete output tree, which is the directory embedded by Go. The tracked
`internal/webui/dist/index.html` is a small placeholder so Go tests and builds
work before the frontend is built. Generated assets are ignored and must be
rebuilt before producing a release binary.
