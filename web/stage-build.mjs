import { cp, mkdtemp, rename, rm } from 'node:fs/promises'
import { join } from 'node:path'

const parent = '../internal/webui'
const staged = await mkdtemp(join(parent, '.dist-'))
const target = join(parent, 'dist')
const backup = join(parent, '.dist-old')

try {
  await cp('dist', staged, { recursive: true })
  await rm(backup, { recursive: true, force: true })
  await rename(target, backup)
  await rename(staged, target)
  await rm(backup, { recursive: true, force: true })
} catch (error) {
  await rm(staged, { recursive: true, force: true })
  throw error
}
