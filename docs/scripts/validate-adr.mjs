import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import matter from 'gray-matter'

export const requiredSections = [
  'Context',
  'Decision',
  'Invariants',
  'Alternatives Considered',
  'Why Alternatives Were Rejected',
  'Consequences',
  'Operational Implications',
  'API/Protocol Implications',
  'Acceptance Criteria',
  'Deferred Questions',
]

const statuses = new Set(['Proposed', 'Accepted', 'Deprecated', 'Superseded'])
const adrFilename = /^(\d{4})-(.+)\.md$/

export function validateAdr(filename, source) {
  const errors = []
  const match = adrFilename.exec(filename)
  if (!match) return [`${filename}: filename must begin with a four-digit ADR number`]

  const [number, slug] = match.slice(1)
  const { data, content } = matter(source)
  const label = `ADR ${number}`

  if (data.adr !== Number(number)) errors.push(`${label}: frontmatter adr must be ${Number(number)}`)
  if (typeof data.title !== 'string' || !data.title.startsWith(`${label} - `)) {
    errors.push(`${label}: frontmatter title must begin with "${label} - "`)
  }
  if (typeof data.description !== 'string' || data.description.trim().length < 20) {
    errors.push(`${label}: frontmatter description must be at least 20 characters`)
  }
  if (!statuses.has(data.status)) errors.push(`${label}: frontmatter status must be one of ${[...statuses].join(', ')}`)
  const rawDate = source.match(/^date:\s*(\d{4}-\d{2}-\d{2})\s*$/m)?.[1]
  const parsedDate = rawDate ? new Date(`${rawDate}T00:00:00Z`) : undefined
  if (
    !(data.date instanceof Date) ||
    Number.isNaN(data.date.valueOf()) ||
    !rawDate ||
    parsedDate.toISOString().slice(0, 10) !== rawDate
  ) {
    errors.push(`${label}: frontmatter date must be an ISO date`)
  }
  if (!Array.isArray(data.tags) || !data.tags.includes('adr')) errors.push(`${label}: frontmatter tags must include "adr"`)
  if (!new RegExp(`^# ${label} [—-] `, 'm').test(content)) {
    errors.push(`${label}: H1 must begin with "# ${label} - " or "# ${label} — "`)
  }
  if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug)) errors.push(`${label}: filename slug must be kebab-case`)

  const headings = new Set([...content.matchAll(/^##\s+(.+?)\s*$/gm)].map((heading) => heading[1]))
  for (const section of requiredSections) {
    if (!headings.has(section)) errors.push(`${label}: missing required section "${section}"`)
  }
  return errors
}

export function validateDirectory(directory) {
  if (!existsSync(directory)) return [`ADR directory does not exist: ${directory}`]
  return readdirSync(directory)
    .filter((entry) => entry.endsWith('.md'))
    .flatMap((entry) => validateAdr(entry, readFileSync(resolve(directory, entry), 'utf8')))
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const errors = validateDirectory(resolve(import.meta.dirname, '..', 'adr'))
  if (errors.length > 0) {
    console.error(errors.join('\n'))
    process.exitCode = 1
  } else {
    console.log('ADR validation passed.')
  }
}
