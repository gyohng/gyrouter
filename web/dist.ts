// Run after `quasar build`. Quasar empties the directory it builds into, and the Go embed
// needs dist/.gitkeep to stay, so the build lands in .quasar/dist and is copied in here.
import fs from 'node:fs'

const built = import.meta.dir + '/.quasar/dist',
  dist = import.meta.dir + '/dist'

for (const name of fs.readdirSync(dist)) {
  if (name !== '.gitkeep') fs.rmSync(`${dist}/${name}`, { recursive: true })
}

fs.cpSync(built, dist, { recursive: true })
