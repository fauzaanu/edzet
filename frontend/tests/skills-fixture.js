// The real Svelte components and generated Wails calls, with an in-memory
// desktop transport. No GitHub access, vault or native window is needed.
import { mount, unmount } from 'svelte'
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
const repo = 'anthropics/skills'
const registries = [{ id: repo, repo, ref: 'HEAD', label: 'Anthropic Agent Skills', curated: true },
  { id: 'vercel-labs/agent-skills', repo: 'vercel-labs/agent-skills', ref: 'HEAD', label: 'Vercel Agent Skills', curated: true }]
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
  BrowseSkillRegistry: () => ({ skills: remote, fromCache: true, cacheNotice: 'GitHub is unavailable. Showing the offline catalog.' }),
  PreviewRemoteSkill: (_, ref, path) => {
    const card = remote.find(c => c.path === path)
    return { card, detail: detail(card), repoUrl: 'https://github.com/' + repo }
  },
  InstallRemoteSkill: (_, ref, path, overwrite) => {
    const skill = remote.find(s => s.path === path)
    window.installed = { name: skill.name, overwrite }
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
    return JSON.parse(JSON.stringify(methods[__METHODS__[args.methodID]]?.(...parameters) ?? []))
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
