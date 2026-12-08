const REDACTED_PLACEHOLDER = '[REDACTED]'
const UPSTREAM_PLACEHOLDER = '[upstream]'
const MAX_RECURSION_DEPTH = 24
const MAX_TEXT_BYTES = 256 * 1024
const MAX_NODES = 10000

function isUpstreamURLKey(key: string): boolean {
  return key.trim().toLowerCase().replace(/[^a-z0-9]/g, '') === 'upstreamurl'
}

function sanitizeURLText(raw: string): string {
  // Decode JSON-escaped slashes even when the surrounding JSON is truncated.
  const text = raw.replace(/\\+\//g, '/')
  return text.replace(/(?:https?:|wss?:)\/+[^\s"'<>\\]*|\/\/[^\s"'<>\\]+/gi, (match) => {
    const suffix = match.match(/[.,);\]}]+$/)?.[0] || ''
    const clean = suffix ? match.slice(0, -suffix.length) : match
    const prefix = clean.match(/^(?:(?:https?|wss?):)?(\/+)/i)
    // Non-canonical authorities are ambiguous: never mistake the host for a path.
    if (!prefix || prefix[1] !== '//') return UPSTREAM_PLACEHOLDER + suffix
    const rest = clean.slice(prefix[0].length)
    // Split query/fragment BEFORE looking for a path (a query may contain '/').
    const authorityAndPath = rest.split(/[?#]/, 1)[0]
    const slash = authorityAndPath.indexOf('/')
    const path = slash < 0 ? '' : authorityAndPath.slice(slash)
    return UPSTREAM_PLACEHOLDER + path + suffix
  })
}

function sanitizeFallback(text: string): string {
  // Recover field boundaries in escaped/truncated embedded JSON as well.
  const decoded = text.replace(/\\+"/g, '"')
  const upstreamKey = 'upstream[\\s_.-]*url'
  return sanitizeURLText(decoded)
    .replace(new RegExp(`("${upstreamKey}"\\s*:\\s*")[^"]*("|$)`, 'gi'), `$1${REDACTED_PLACEHOLDER}$2`)
    .replace(new RegExp(`((?:${upstreamKey})\\s*[:=]\\s*)[^\\s,}\\]]+`, 'gi'), `$1${REDACTED_PLACEHOLDER}`)
}

function redactUpstreamFields(value: unknown, budget: { nodes: number }, depth = 0): unknown {
  // Never return an unvisited subtree when a limit is reached.
  if (depth >= MAX_RECURSION_DEPTH || --budget.nodes < 0) return REDACTED_PLACEHOLDER
  if (Array.isArray(value)) {
    return value.map((item) => redactUpstreamFields(item, budget, depth + 1))
  }
  if (value && typeof value === 'object') {
    const result: Record<string, unknown> = Object.create(null)
    for (const [key, item] of Object.entries(value)) {
      if (!isUpstreamURLKey(key)) result[key] = redactUpstreamFields(item, budget, depth + 1)
    }
    return result
  }
  if (typeof value === 'string') {
    if (value.length > MAX_TEXT_BYTES) return REDACTED_PLACEHOLDER
    try {
      // Parse before text rewriting so escaped nested JSON keeps its field semantics.
      const parsed: unknown = JSON.parse(value)
      if (parsed && typeof parsed === 'object') {
        return JSON.stringify(redactUpstreamFields(parsed, budget, depth + 1))
      }
      if (typeof parsed === 'string') {
        return JSON.stringify(redactUpstreamFields(parsed, budget, depth + 1))
      }
    } catch { /* Plain text or malformed JSON uses the fail-closed fallback. */ }
    return sanitizeFallback(value)
  }
  return value
}

export function sanitizeUpstreamDisplayText(raw: string | null | undefined): string {
  const text = String(raw || '')
  if (!text) return ''
  if (text.length > MAX_TEXT_BYTES) return REDACTED_PLACEHOLDER
  try {
    return JSON.stringify(redactUpstreamFields(JSON.parse(text), { nodes: MAX_NODES }))
  } catch {
    return sanitizeFallback(text)
  }
}
