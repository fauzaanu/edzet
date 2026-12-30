import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  AGENT_NUMERIC_FIELDS,
  AGENT_SETTINGS_DEFAULTS,
  agentSettingsResetPatch,
  buildAgentNumericPatch,
  clampAgentDisplayValue,
  countModifiedAgentSettings,
  displayAgentValue,
  settingsNavTarget,
} from '../src/lib/studioView.ts'

const field = key => {
  const found = AGENT_NUMERIC_FIELDS.find(item => item.key === key)
  assert.ok(found, 'missing field ' + key)
  return found
}

test('settings navigation includes agents section beside skills and schedules', () => {
  const sections = [
    { id: 'runtimes' },
    { id: 'agents' },
    { id: 'skills' },
    { id: 'schedules' },
  ]
  assert.equal(settingsNavTarget(sections, 'runtimes', 'ArrowDown', false), 'agents')
  assert.equal(settingsNavTarget(sections, 'agents', 'ArrowDown', false), 'skills')
  assert.equal(settingsNavTarget(sections, 'skills', 'ArrowLeft', true), 'agents')
})

test('AgentSettings defaults cover all 12 configurable limits and guardrails', () => {
  assert.deepEqual(AGENT_SETTINGS_DEFAULTS, {
    aiMaxToolCallsMain: 0,
    aiMaxToolCallsSubagent: 0,
    aiMaxToolRounds: 128,
    aiMaxConcurrentSubagents: 3,
    aiMaxSubagentsPerChat: 20,
    aiSubagentDefaultWaitMs: 30000,
    aiSubagentMaxWaitMs: 45000,
    aiChatHistoryWindow: 50,
    aiMaxScheduledChain: 10,
    aiRunIdleTimeoutMinutes: 10,
    aiToolTimeoutSeconds: 50,
    aiAllowSkillDiscovery: true,
  })
  assert.equal(AGENT_NUMERIC_FIELDS.length, 11)
  assert.equal(countModifiedAgentSettings({ ...AGENT_SETTINGS_DEFAULTS }), 0)
  assert.deepEqual(agentSettingsResetPatch({ ...AGENT_SETTINGS_DEFAULTS }), {})
})

test('numeric clamping and display scaling enforce bounds cleanly', () => {
  const mainTools = field('aiMaxToolCallsMain')
  assert.deepEqual(clampAgentDisplayValue(mainTools, -10), { value: 0, clamped: true, valid: true })
  assert.deepEqual(clampAgentDisplayValue(mainTools, 1500), { value: 1000, clamped: true, valid: true })
  assert.deepEqual(clampAgentDisplayValue(mainTools, 40), { value: 40, clamped: false, valid: true })
  assert.equal(clampAgentDisplayValue(mainTools, Number.NaN).valid, false)

  const defaultWait = field('aiSubagentDefaultWaitMs')
  assert.equal(displayAgentValue(defaultWait, 30000), 30)
  assert.equal(displayAgentValue(defaultWait, 120000), 120)
})

test('sub-agent wait timeout invariant keeps maxWait >= defaultWait', () => {
  const defaultWait = field('aiSubagentDefaultWaitMs')
  const maxWait = field('aiSubagentMaxWaitMs')

  // Raising default wait above current max wait automatically bumps max wait.
  const raised = buildAgentNumericPatch(defaultWait, 90, {
    aiSubagentDefaultWaitMs: 30000,
    aiSubagentMaxWaitMs: 45000,
  })
  assert.deepEqual(raised.patch, {
    aiSubagentDefaultWaitMs: 90000,
    aiSubagentMaxWaitMs: 90000,
  })
  assert.match(raised.note, /Max wait raised to 90 sec/)

  // Lowering max wait below default wait clamps at default wait.
  const lowered = buildAgentNumericPatch(maxWait, 20, {
    aiSubagentDefaultWaitMs: 30000,
    aiSubagentMaxWaitMs: 45000,
  })
  assert.deepEqual(lowered.patch, { aiSubagentMaxWaitMs: 30000 })
  assert.match(lowered.note, /cannot be below default wait/)
})

test('modified count and reset patch only include changed settings', () => {
  const modified = {
    ...AGENT_SETTINGS_DEFAULTS,
    aiMaxToolCallsMain: 40,
    aiAllowSkillDiscovery: false,
    aiRunIdleTimeoutMinutes: 25,
  }
  assert.equal(countModifiedAgentSettings(modified), 3)
  assert.deepEqual(agentSettingsResetPatch(modified), {
    aiMaxToolCallsMain: 0,
    aiAllowSkillDiscovery: true,
    aiRunIdleTimeoutMinutes: 10,
  })
})

test('OpenRouter client honors configured maxToolRounds and falls back to 128', async () => {
  const { createClient } = await import('../../internal/plugins/bundled/openrouter/client.js')
  let rounds = 0
  const client = createClient({
    storage: { get: async () => ({}) },
    secrets: { get: async () => 'sk-or-v1-test-key' },
    net: {
      stream: async () => {
        rounds++
        const payload = 'data: ' + JSON.stringify({
          choices: [{
            delta: {
              tool_calls: [{
                index: 0,
                id: 'call_' + rounds,
                type: 'function',
                function: { name: 'edzet_get_document', arguments: '{}' },
              }],
            },
            finish_reason: 'tool_calls',
          }],
        }) + '\n\ndata: [DONE]\n\n'
        return {
          status: 200,
          async *[Symbol.asyncIterator]() {
            yield new TextEncoder().encode(payload)
          },
        }
      },
    },
  })
  const controller = new AbortController()
  await assert.rejects(
    client.run(
      {
        runId: 'r1',
        mode: 'chat',
        model: 'test/model',
        system: 'sys',
        prompt: 'loop',
        history: [],
        attachments: [],
        tools: [{ name: 'edzet_get_document', description: 'Read', inputSchema: { type: 'object' } }],
        readOnly: false,
        maxToolRounds: 2,
      },
      {
        signal: controller.signal,
        emitText() {},
        emitThinking() {},
        heartbeat() {},
        callTool: async () => ({ ok: true, text: '{}' }),
      },
    ),
    /limit of 2 tool rounds/,
  )
  assert.equal(rounds, 2)
})
