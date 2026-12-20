// The real Svelte components and generated Wails calls, with an in-memory
// desktop transport. No GitHub access, vault or native window is needed.
import { mount, unmount } from 'svelte'
import { parse } from 'yaml'
import { setTransport } from '@wailsio/runtime'
import { connectSkills } from '../src/lib/studioView'
import Settings from '../src/lib/components/SettingsView.svelte'
import Masthead from '../src/lib/components/Masthead.svelte'
import { editor } from '../src/lib/stores/editor.svelte'
import Chat from '../src/lib/components/SkillsManager.svelte'
import ChatOptions from '../src/lib/components/ChatOptionsModal.svelte'
import '../src/app.css'

const body = '# Review a draft\n\nRead the text once before making changes.\n\n- Keep the author’s voice.\n- Explain **important edits**.\n\nދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުން ކިޔާލާށެވެ.'
const skills = [
  ['editorial-review', 'user', 'Review articles for clarity, consistency and tone.', ['note', 'article']],
  ['island-notes', 'vault', 'ދިވެހި ބަހުން ލިޔެފައިވާ ލިޔުން ކިޔާލާށެވެ.'],
  ['layout-guide', 'plugin', 'Adapt a layout to the material and its intended readers.', ['presentation']],
  ['research-brief', 'bundled', 'Organize source material and summarize the evidence.'],
  ['sheet-review', 'plugin', 'Check spreadsheet formulas and document assumptions.'],
  ['writing-assistant', 'bundled', 'Offer detailed writing feedback in English or Dhivehi.'],
].map(([name, source, description, defaultFor = []]) => ({
  name, source, owner: source === 'plugin' ? 'design-tools' : '', description, defaultFor,
  editable: source === 'user', enabled: name !== 'sheet-review', companionFiles: 2,
}))
const files = { 'references/voice.md': 'Write in a warm, direct voice.\n\nUse concrete examples.', 'assets/examples.txt': 'Case study' }
const listFiles = () => Object.entries(files).map(([path, text]) => ({ path, size: text.length }))
function detail(skill) {
  const defaults = skill.defaultFor?.length ? 'metadata:\n  edzet-default-for: ' + skill.defaultFor.join(', ') + '\n' : ''
  const raw = '---\nname: ' + skill.name + '\ndescription: ' + skill.description + '\nlicense: MIT\ncompatibility: Edzet\nallowed-tools: Read Search\n' + defaults + 'custom: keep\n---\n\n' + body
  return { skill, raw, body, files: listFiles() }
}
const essentials = 'edzet-work-essentials'
const repo = 'anthropics/knowledge-work-plugins'
const registries = [
  { id: essentials, kind: 'curated', label: 'Work Essentials · Curated for Edzet', curated: true },
  { id: 'skills-sh', kind: 'directory', label: 'Public Directory · skills.sh Search', curated: true },
  ...[
    [repo, 'Knowledge Work Skills'],
    ['claude-office-skills/skills', 'Office & Business Skills'],
    ['Imbad0202/academic-research-skills', 'Academic Research Skills'],
    ['Master-cai/Research-Paper-Writing-Skills', 'Research Writing Skills'],
    ['K-Dense-AI/scientific-agent-skills', 'Scientific & Quantitative Skills'],
  ].map(([repo, label]) => ({ id: repo, repo, label, ref: 'HEAD', kind: 'github', curated: true })),
]
const documents = import.meta.glob('../../internal/skills/essentials/*.md', { query: '?raw', import: 'default', eager: true })
const work = ['language-fundamentals', 'web-research-methodology', 'executive-briefs', 'meeting-notes-actions',
  'spreadsheet-modeling', 'data-storytelling', 'presentation-storytelling', 'editorial-copyediting',
  'academic-literature-review', 'project-proposals'].map(name => {
    const raw = documents['../../internal/skills/essentials/' + name + '.md']
    const [, header, body] = raw.split('---\n')
    const { description, metadata, license } = parse(header)
    const card = { name, description, ...metadata, license, kind: 'curated', repo: essentials, ref: '', path: name + '/SKILL.md', companionFiles: 0 }
    return { card, detail: { skill: card, raw, body, files: [] }, repoUrl: '' }
  })
const publicSkills = [
  ['web-research', 'langchain-ai/deepagents', 12432],
  ['deep-research', 'research-tools/field-notes', 9678],
  ['web-research', 'workflows/research', 6073],
  ['source-verification', 'research-tools/field-notes', 5812],
  ['literature-search', 'academia/review', 725],
  ['evidence-matrix', 'policy/analysis', 1],
].map(([name, repo, installs]) => ({ name, repo, installs, path: 'skills-sh:' + name, kind: 'directory', ref: 'HEAD' }))
const remote = skills.map((skill, i) => ({
  ...skill, name: i === 0 ? 'copy-editor' : skill.name, repo, ref: 'HEAD', path: 'skills/' + skill.name + '/SKILL.md', license: 'MIT',
  installed: [2, 3].includes(i), updateAvailable: i === 3, installedSource: i === 5 ? 'user' : '',
}))
const methods = {
  CreateSkill: input => {
    window.created = input
    const skill = { ...skills[0], name: input.name }
    skills.push(skill)
    return { ...detail(skill), raw: input.raw }
  },
  UpdateSkill: input => {
    window.updated = input
    return { ...detail(skills.find(s => s.name === input.name)), raw: input.raw }
  },
  ListSkills: () => skills,
  ReloadSkills: () => skills,
  GetSkill: name => detail(skills.find(s => s.name === name)),
  ToggleSkill: (name, enabled) => Object.assign(skills.find(s => s.name === name), { enabled }),
  ForkSkill: (name, copy) => {
    const next = { ...skills.find(s => s.name === name), name: copy, source: 'user', editable: true }
    skills.push(next)
    return detail(next)
  },
  ReadSkillFile: (_, path) => files[path],
  WriteSkillFile: (_, path, text) => { files[path] = text },
  DeleteSkillFile: (_, path) => { delete files[path] },
  ListSkillFiles: listFiles,
  ListSkillRegistries: () => registries,
  AddSkillRegistry: spec => {
    const item = { id: spec, label: spec, repo: spec, ref: 'HEAD', kind: 'github', curated: false }
    registries.push(item)
    return item
  },
  RemoveSkillRegistry: id => registries.splice(registries.findIndex(item => item.id === id), 1),
  BrowseSkillRegistry: async (id, query) => {
    if (id === essentials) return { skills: work.map(item => item.card) }
    if (id === 'skills-sh') {
      window.directoryQuery = query
      if (query === 'slow') await new Promise(resolve => { window.finishSlowSearch = resolve })
      const skills = !query || query === 'Web research' ? publicSkills : [{ ...publicSkills[0], name: query + ' guide' }]
      return { skills }
    }
    return { skills: remote, fromCache: true, cacheNotice: 'GitHub is unavailable. Showing the offline catalog.' }
  },
  PreviewRemoteSkill: (repo, ref, path) => {
    if (repo === essentials) return work.find(item => item.card.path === path)
    const hit = publicSkills.find(c => c.repo === repo && c.path === path)
    const card = hit ? { ...hit, description: 'Review source material and check claims.', path: 'skills/' + hit.name + '/SKILL.md', companionFiles: 2 } : remote.find(c => c.path === path)
    return { card, detail: detail(card), repoUrl: 'https://github.com/' + repo }
  },
  ReadRemoteSkillFile: (_, ref, doc, path) => files[path],
  InstallRemoteSkill: (repo, ref, path, overwrite) => {
    const skill = remote.find(s => s.path === path) ?? { name: path.split('/').at(-2) }
    window.installed = { name: skill.name, overwrite }
    window.installLocation = { repo, ref, path }
    return detail(skill)
  },
  DocumentSkillDraft: input => ({ name: 'review-guide', description: 'Review a draft', body: input.content }),
  SaveDocumentAsSkill: input => {
    window.saved = input
    const skill = { ...skills[0], ...input, source: 'user' }
    skills.push(skill)
    return detail(skill)
  },
}
setTransport({
  async call(object, method, name, args) {
    if (object !== 0) return false
    const parameters = JSON.parse(JSON.stringify(args.args))
    return JSON.parse(JSON.stringify(await methods[__METHODS__[args.methodID]]?.(...parameters) ?? []))
  },
})
const target = document.querySelector('#app')
target.className = 'app'
target.style.cssText = 'display:flex;flex-direction:column;align-items:stretch;color-scheme:light;--writing-font:"Source Serif 4",Faruma,serif'
const noop = () => {}
let current
function show(component, props) {
  if (current) void unmount(current)
  target.style.alignItems = component === Chat ? 'center' : 'stretch'
  current = mount(component, { target, props })
}
window.settings = () => show(Settings, { section: 'skills', onclose: noop })
connectSkills(async name => {
  window.settings()
  await current.revealSkills(name)
})
window.chat = () => show(Chat, { selection: [], onchange: noop, onmodechange: noop })
window.options = () => show(ChatOptions, { selection: [], onskillschange: noop, onskillmodechange: noop, onsubagentschange: noop, onclose: noop })
window.exportMenu = () => {
  editor.draft = { document: { id: 'draft', title: 'Review guide', kind: 'note', body } }
  show(Masthead, { active: true, toolWidth: 44, onmailmerge: noop, onopen: noop, onreview: noop,
    studioView: null, studioViewTitle: '', onphone: noop, ontoggleplugins: noop, ontogglesettings: noop,
    ontogglebenchmark: noop, onexported: noop })
}
window.settings()
