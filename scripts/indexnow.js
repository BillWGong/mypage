import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { ESSAYS_PATH, SITE_URL, loadEssays } from './essays.js'

const KEY = 'a3806e5d38a31a752d140f7921187d3d'
const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const keyFile = path.join(projectRoot, 'public', `${KEY}.txt`)

if (!fs.existsSync(keyFile) || fs.readFileSync(keyFile, 'utf8').trim() !== KEY) {
  throw new Error(`IndexNow key file is missing or invalid: ${keyFile}`)
}

const { essays } = loadEssays()
const urls = [SITE_URL + '/', SITE_URL + ESSAYS_PATH, ...essays.map((essay) => `${SITE_URL}${essay.path}`)]

const response = await fetch('https://api.indexnow.org/indexnow', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json; charset=utf-8' },
  body: JSON.stringify({
    host: new URL(SITE_URL).host,
    key: KEY,
    keyLocation: `${SITE_URL}/${KEY}.txt`,
    urlList: urls,
  }),
})

console.log(`IndexNow responded ${response.status} ${response.statusText}`)
const body = await response.text()
if (body) console.log(body)
if (!response.ok) process.exitCode = 1
