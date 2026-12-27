// Prints what upstream's background commands make of the logs, cursors and
// arguments on stdin. TestUpstreamWatch runs it.
import { readFileSync, writeFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { pathToFileURL } from 'node:url'

const [checkout, scratch] = process.argv.slice(2)
const load = (file) =>
  import(pathToFileURL(join(checkout, 'packages/oracles/oracle-gaps', file)))
const { Refusal } = await load('ending.mjs')
const { parseStopArgs, parseWatchArgs, resumeLine, scanLog } =
  await load('watch.mjs')
const cases = JSON.parse(readFileSync(0, 'utf8'))

const scan = ({ text, from }) => {
  const log = join(scratch, 'log')
  writeFileSync(log, text)
  const { lines, done, nextLine } = scanLog(log, from)
  return { lines, done, next: nextLine }
}
// The options that the arguments give, or null when upstream refuses them.
const parsed = (parse) => (args) => {
  try {
    const { log = '', fromLine = 0 } = parse(args, scratch)
    return { log: log && relative(scratch, log), from: fromLine }
  } catch (error) {
    if (error instanceof Refusal) return null
    throw error
  }
}
console.log(
  JSON.stringify({
    scans: cases.scans.map(scan),
    cursors: cases.cursors.map((text) => resumeLine(undefined, text)),
    watch: cases.args.map(parsed(parseWatchArgs)),
    stop: cases.args.map(parsed(parseStopArgs)),
  }),
)
