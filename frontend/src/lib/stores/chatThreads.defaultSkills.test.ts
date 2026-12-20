// @ts-ignore vitest is resolved at test runtime
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../api/chat', () => ({
  chat: {
    CreateThread: vi.fn(),
    ListThreads: vi.fn(),
    ListMessages: vi.fn(),
    ListSubagents: vi.fn(),
    UpdateSettings: vi.fn(),
  },
  Relation: { RelationChat: 'chat', RelationSubagent: 'subagent' },
  onChatChanged: () => () => {},
  onChatSubagent: () => () => {},
}))

import { chatThreads, defaultSkillsForScope } from './chatThreads.svelte'
import { skillsManager } from './skillsManager.svelte'
import { workspaceMode } from './mode.svelte'
import { studio } from './workspace.svelte'
import { SkillSource, type SkillInfo } from '../api/skills'

function skill(overrides: Partial<SkillInfo> & { name: string }): SkillInfo {
  return {
    name: overrides.name,
    description: overrides.description ?? '',
    source: overrides.source ?? SkillSource.SourceBundled,
    enabled: overrides.enabled ?? true,
    editable: false,
    companionFiles: 0,
    hasReferences: false,
    defaultFor: overrides.defaultFor ?? null,
  }
}

describe('default-on skills preselection for chat drafts', () => {
  beforeEach(() => {
    chatThreads.scopes = {}
    chatThreads.threads = {}
    skillsManager.available = [
      skill({ name: 'presentation-designer', defaultFor: ['presentation'], enabled: true }),
      skill({ name: 'writing-styles', enabled: true }),
    ]
    workspaceMode.current = 'documents'
    studio.documents = []
  })

  it('preselects presentation-designer for a new presentation-scoped draft when enabled', () => {
    studio.documents = [{ id: 'deck-1', kind: 'presentation' } as never]
    const scope = { projectId: 'proj-1', documentId: 'deck-1' }

    const settings = chatThreads.settings(scope)
    expect(settings.skills).toEqual(['presentation-designer'])
  })

  it('preselects presentation-designer for a new folder-scoped draft in Slides mode', () => {
    workspaceMode.current = 'presentations'
    const scope = { projectId: 'proj-1', documentId: '' }

    const settings = chatThreads.settings(scope)
    expect(settings.skills).toEqual(['presentation-designer'])
  })

  it('does NOT preselect presentation-designer for a document-scoped draft in Docs mode', () => {
    studio.documents = [{ id: 'doc-1', kind: 'note' } as never]
    workspaceMode.current = 'documents'
    const scope = { projectId: 'proj-1', documentId: 'doc-1' }

    const settings = chatThreads.settings(scope)
    expect(settings.skills).toEqual([])
  })

  it('does NOT preselect a disabled skill', () => {
    const scope = { projectId: 'proj-1', documentId: 'deck-2' }
    const selected = defaultSkillsForScope(scope, {
      documentKind: 'presentation',
      availableSkills: [
        skill({ name: 'presentation-designer', defaultFor: ['presentation'], enabled: false }),
      ],
    })
    expect(selected).toEqual([])
  })

  it('persists unchecking a preselected skill on the draft and never re-adds it', async () => {
    studio.documents = [{ id: 'deck-3', kind: 'presentation' } as never]
    const scope = { projectId: 'proj-1', documentId: 'deck-3' }

    // Initial draft has presentation-designer preselected.
    expect(chatThreads.settings(scope).skills).toEqual(['presentation-designer'])

    // User unchecks it.
    await chatThreads.updateSettings(scope, { skills: [] })

    // Subsequent reads keep the user's choice and never re-add presentation-designer.
    expect(chatThreads.settings(scope).skills).toEqual([])
  })
})
