import { describe, expect, it } from 'vitest'
import { sanitizeUpstreamDisplayText } from './upstreamRedaction'

describe('sanitizeUpstreamDisplayText', () => {
  it.each([
    ['https://private.example?token=/SECRET', '[upstream]'],
    ['https:///private.example/v1?token=SECRET', '[upstream]'],
    ['https://private.example/v1/messages?token=/SECRET', '[upstream]/v1/messages'],
    ['https:\\/\\/private.example\\/v1?token=SECRET', '[upstream]/v1'],
  ])('redacts ambiguous and escaped URL %s', (url, expected) => {
    expect(sanitizeUpstreamDisplayText(`POST ${url} failed req_123`)).toBe(`POST ${expected} failed req_123`)
  })

  it('removes bare host:port fields inside multiply encoded JSON strings', () => {
    const nested = JSON.stringify({ upstream_url: 'private.example:8443', message: 'req_123 /v1/messages' })
    const result = sanitizeUpstreamDisplayText(JSON.stringify({ detail: JSON.stringify({ nested }) }))
    expect(result).not.toContain('private.example')
    expect(result).not.toContain('8443')
    expect(result).not.toContain('upstream_url')
    expect(result).toContain('req_123 /v1/messages')
  })

  it('redacts bare hosts in truncated escaped JSON', () => {
    const result = sanitizeUpstreamDisplayText('broken {\\"upstream_url\\":\\"private.example:8443\\", \\"request_id\\":\\"req_123\\"')
    expect(result).not.toContain('private.example')
    expect(result).not.toContain('8443')
    expect(result).toContain('req_123')
  })

  it('fails closed on deep, broad and oversized input', () => {
    let value: unknown = { upstream_url: 'private.example:8443', message: 'SECRET' }
    for (let i = 0; i < 30; i++) value = { nested: value }
    expect(sanitizeUpstreamDisplayText(JSON.stringify(value))).not.toContain('SECRET')
    const wide = Array.from({ length: 10010 }, () => ({ upstream_url: 'private.example:8443' }))
    expect(sanitizeUpstreamDisplayText(JSON.stringify(wide))).not.toContain('private.example')
    expect(sanitizeUpstreamDisplayText('x'.repeat(256 * 1024) + 'SECRET')).toBe('[REDACTED]')
  })

  it('removes upstream URL fields from JSON recursively', () => {
    const result = sanitizeUpstreamDisplayText(JSON.stringify({
      error: {
        upstream_url: 'https://secret.example/v1/messages?key=hidden',
        upstreamUrl: 'https://other.example/v1/chat',
        message: 'request to https://secret.example/v1/messages?key=hidden failed'
      }
    }))

    expect(result).not.toContain('secret.example')
    expect(result).not.toContain('other.example')
    expect(result).not.toContain('key=hidden')
    expect(result).not.toContain('upstream_url')
    expect(result).not.toContain('upstreamUrl')
    expect(result).toContain('[upstream]/v1/messages')
  })

  it('redacts host and query from plain text while preserving the path', () => {
    const result = sanitizeUpstreamDisplayText(
      'POST https://internal.example:8443/v1/responses?api_key=secret returned 502'
    )

    expect(result).toBe('POST [upstream]/v1/responses returned 502')
  })

  it('redacts upstream URL assignments in non-JSON text', () => {
    const result = sanitizeUpstreamDisplayText(
      'upstream_url=https://private.example/v1/chat?token=secret'
    )

    expect(result).not.toContain('private.example')
    expect(result).not.toContain('token=secret')
  })

  it('redacts the failover array returned by image generation timeouts', () => {
    const result = sanitizeUpstreamDisplayText(JSON.stringify([
      {
        kind: 'failover',
        message: 'Upstream request timed out.',
        platform: 'openai',
        proxy_id: null,
        account_id: 1750,
        at_unix_ms: 1789696568334,
        proxy_name: 'direct/no_proxy',
        account_name: '02生图',
        upstream_url: 'http://198.51.100.58:10058/v1/images/generations',
        upstream_status_code: 502
      }
    ]))

    expect(result).not.toContain('198.51.100.58')
    expect(result).not.toContain('10058')
    expect(result).not.toContain('upstream_url')
    expect(result).toContain('Upstream request timed out.')
    expect(result).toContain('02生图')
    expect(result).toContain('"account_id":1750')
    expect(result).toContain('"upstream_status_code":502')
  })

  it('removes case and separator variants of upstream URL keys recursively', () => {
    const result = sanitizeUpstreamDisplayText(JSON.stringify({
      Upstream_URL: 'https://one.example/v1/a',
      nested: [
        { UPSTREAMURL: 'https://two.example/v1/b' },
        { 'upstream-url': 'https://three.example/v1/c' },
        { 'upstream url': 'https://four.example/v1/d' }
      ]
    }))

    expect(result).not.toContain('example')
    expect(result).not.toMatch(/upstream.?url/i)
    expect(result).toBe('{"nested":[{},{},{}]}')
  })

  it('redacts http, https, ws, wss and protocol-relative URLs in nested strings', () => {
    const result = sanitizeUpstreamDisplayText(JSON.stringify({
      values: [
        'http://one.example:8080/v1/a?key=secret',
        'https://two.example/v1/b#fragment',
        'ws://three.example/socket?token=secret',
        'wss://four.example/socket/path?token=secret',
        '//five.example/v1/e?token=secret'
      ]
    }))

    expect(result).not.toContain('example')
    expect(result).not.toContain('secret')
    expect(result).toContain('[upstream]/v1/a')
    expect(result).toContain('[upstream]/socket/path')
    expect(result).toContain('[upstream]/v1/e')
  })

  it('redacts URL text and URL assignments in malformed JSON fallback text', () => {
    const result = sanitizeUpstreamDisplayText(
      '[{"message":"request to https://hidden.example/v1/images?token=secret failed", upstream-url=wss://socket.example/ws?key=secret]'
    )

    expect(result).not.toContain('hidden.example')
    expect(result).not.toContain('socket.example')
    expect(result).not.toContain('token=secret')
    expect(result).not.toContain('key=secret')
    expect(result).toContain('[upstream]/v1/images')
  })

  it('redacts escaped URLs and parses nested JSON strings', () => {
    const result = sanitizeUpstreamDisplayText(
      '{"detail":"{\\"upstream_url\\":\\"https:\\/\\/private.example:8443\\/v1?token=SECRET\\"}"}'
    )

    expect(result).not.toContain('private.example')
    expect(result).not.toContain('SECRET')
    expect(result).not.toContain('upstream_url')
  })

  it('fails closed for malformed escaped URL text while preserving path', () => {
    const result = sanitizeUpstreamDisplayText(
      'request failed: https:\\/\\/private.example\\/v1?token=SECRET'
    )

    expect(result).not.toContain('private.example')
    expect(result).not.toContain('SECRET')
    expect(result).toContain('[upstream]/v1')
  })
})
