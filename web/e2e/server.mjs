import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { spawn, spawnSync } from 'node:child_process'

const root = resolve('..')
const temp = await mkdtemp(join(tmpdir(), 'subforge-e2e-'))
const dataDir = join(temp, 'data')
const binary = join(temp, 'subforge')
const port = process.env.E2E_PORT ?? '4179'
const run = (command, args) => {
  const result = spawnSync(command, args, { cwd: root, stdio: 'inherit' })
  if (result.status !== 0) process.exit(result.status ?? 1)
}
run('go', ['build', '-o', binary, './cmd/subforge'])
if (process.env.E2E_CLEAN !== 'true') run('go', ['run', './web/e2e/seed.go', dataDir])
const server = spawn(binary, [], { cwd: root, stdio: 'inherit', env: { ...process.env, SUBFORGE_LISTEN: `127.0.0.1:${port}`, SUBFORGE_DATA_DIR: dataDir, SUBFORGE_COOKIE_SECURE: 'false', SUBFORGE_ADMIN_PASSWORD: 'e2e-admin-password' } })
const shutdown = () => { server.kill('SIGTERM'); void rm(temp, { recursive: true, force: true }) }
process.on('SIGINT', shutdown)
process.on('SIGTERM', shutdown)
server.on('exit', code => { void rm(temp, { recursive: true, force: true }); process.exit(code ?? 0) })
