import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  DEFAULT_CLOUDFLARE_LOCAL_PORT,
  formatEndpointHost,
  normalizeCloudflareHostname,
  validLocalPort,
  validRelayUrl,
} from '../src/lib/remoteUrl.ts'

test('validRelayUrl matches Go transport.ValidRelayURL for wss:// origins', () => {
  for (const valid of [
    'wss://relay.edzet.com',
    'wss://example.org/',
    'wss://example.org:8443',
    'wss://example.org:8443/',
    'wss://example.org:443',
    'wss://sub.domain.example.org:65535',
  ]) {
    assert.equal(validRelayUrl(valid), true, `expected valid: ${valid}`)
  }

  for (const invalid of [
    '',
    ' ',
    'https://example.org',
    'http://example.org',
    'ws://example.org',
    'ws://127.0.0.1:8787',
    'ws://localhost',
    'wss://',
    'wss://user@example.org',
    'wss://user:pass@example.org',
    'wss://example.org/a',
    'wss://example.org/a/..',
    'wss://example.org//',
    'wss://example.org?',
    'wss://example.org?key=value',
    'wss://example.org#',
    'wss://example.org#frag',
    'wss://example.org:',
    'wss://example.org:0',
    'wss://example.org:00',
    'wss://example.org:99999',
    'wss://example.org:abc',
    'wss://example.org:443:443',
    'wss://example.org ',
    ' wss://example.org',
    'wss://exa mple.org',
    'wss://' + 'a'.repeat(510) + '.com',
  ]) {
    assert.equal(validRelayUrl(invalid), false, `expected invalid: ${invalid}`)
  }
})

test('normalizeCloudflareHostname accepts hostnames and https/wss origins and rejects invalid input', () => {
  assert.equal(normalizeCloudflareHostname('edzet.example.com'), 'wss://edzet.example.com')
  assert.equal(normalizeCloudflareHostname('  Edzet.Example.COM  '), 'wss://edzet.example.com')
  assert.equal(normalizeCloudflareHostname('https://edzet.example.com'), 'wss://edzet.example.com')
  assert.equal(normalizeCloudflareHostname('https://edzet.example.com/'), 'wss://edzet.example.com')
  assert.equal(normalizeCloudflareHostname('wss://edzet.example.com:8443/'), 'wss://edzet.example.com:8443')

  for (const invalid of [
    '',
    'localhost',
    'edzet',
    'http://edzet.example.com',
    'ws://edzet.example.com',
    'ftp://edzet.example.com',
    'edzet.example.com/path',
    'https://edzet.example.com/a/..',
    'edzet.example.com?',
    'edzet.example.com#x',
    'user@edzet.example.com',
    'edzet.example.com:',
    'edzet.example.com:0',
    'edzet.example.com:70000',
    'edzet example.com',
  ]) {
    assert.equal(normalizeCloudflareHostname(invalid), null, `expected null for: ${invalid}`)
  }
})

test('validLocalPort and formatEndpointHost enforce bounds and format cleanly', () => {
  assert.equal(DEFAULT_CLOUDFLARE_LOCAL_PORT, 18787)
  assert.equal(validLocalPort(1024), true)
  assert.equal(validLocalPort(18787), true)
  assert.equal(validLocalPort(65535), true)
  assert.equal(validLocalPort(0), false)
  assert.equal(validLocalPort(1023), false)
  assert.equal(validLocalPort(65536), false)
  assert.equal(validLocalPort(18787.5), false)
  assert.equal(validLocalPort(Number.NaN), false)

  assert.equal(formatEndpointHost('wss://edzet.example.com'), 'edzet.example.com')
  assert.equal(formatEndpointHost('wss://edzet.example.com:8443'), 'edzet.example.com:8443')
  assert.equal(formatEndpointHost(''), '')
})
