// Prints the folder in which upstream's gap check stores the results of each
// package that the arguments name. TestUpstreamStore runs it.
import { realpathSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

const [checkout, ...packages] = process.argv.slice(2)
const { storeDirOf } = await import(
  pathToFileURL(join(checkout, 'packages/oracles/oracle-gaps/evidence.mjs'))
)
console.log(JSON.stringify(packages.map((pkg) => storeDirOf(realpathSync.native(pkg)))))
