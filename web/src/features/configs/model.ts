/**
 * Configs: templates with slots, and a canvas of links, rules and text wired into a config node that writes a file.
 * Nothing here relates to the proxy graph (graph.ts); the Go backend does all the rendering.
 */
export type TemplateFormat = 'singbox' | 'clash' | 'surge' | 'loon';
export type SlotKind = 'text' | 'rules' | 'link';
export type ConfigNodeKind = 'link' | 'rules' | 'text' | 'config';

export const TEMPLATE_FORMATS: Array<{ value: TemplateFormat; label: string }> = [
  { value: 'singbox', label: 'sing-box (JSON)' },
  { value: 'clash', label: 'Clash (YAML)' },
  { value: 'surge', label: 'Surge (conf)' },
  { value: 'loon', label: 'Loon (conf)' },
];

export const SLOT_KINDS: Array<{ value: SlotKind; label: string }> = [
  { value: 'text', label: 'Text' },
  { value: 'rules', label: 'Rules' },
  { value: 'link', label: 'Subscription link' },
];

export interface Slot {
  name: string;
  kind: SlotKind;
  /** Subscription format for link slots. */
  format?: TemplateFormat;
  /** A Surge policy-path only needs the subscription URL. */
  urlOnly?: boolean;
  default: string;
}

export interface Template {
  name: string;
  format: TemplateFormat;
  body: string;
  slots: Slot[];
  externalPolicies?: string[];
}

export interface URLRewrite { from: string; to: string }

export interface RulesOptions {
  downloadDetour?: string;
  clashRewrites?: URLRewrite[];
  singboxRewrites?: URLRewrite[];
}

export interface LinkData { name: string; url: string; format: TemplateFormat; prefix: string; stripEmoji: boolean }
export interface RulesData {
  name: string;
  text: string;
  downloadDetour?: string;
  clashRewrites?: URLRewrite[];
  singboxRewrites?: URLRewrite[];
}
export interface TextData { name: string; text: string }
export interface ConfigData { name: string; template: string; out: string }

export interface ConfigDataByKind {
  link: LinkData;
  rules: RulesData;
  text: TextData;
  config: ConfigData;
}

export interface FileNode {
  id: string;
  type: ConfigNodeKind;
  position: { x: number; y: number };
  data: ConfigDataByKind[ConfigNodeKind];
}

export interface FileEdge {
  id: string;
  source: string;
  sourceHandle: string;
  target: string;
  targetHandle: string;
}

export interface ConfigSet {
  version: number;
  /** Where the configs are written; empty means `out/configs` in the config directory. */
  dir: string;
  rules?: RulesOptions;
  templates: Template[];
  nodes: FileNode[];
  edges: FileEdge[];
}

export interface ConfigOutput {
  nodeId: string;
  name: string;
  template: string;
  path: string;
  content: string;
  error?: string;
}

export interface ConfigsRender {
  issues: Array<{ level: 'error' | 'warning'; message: string; nodeId?: string }>;
  outputs: ConfigOutput[];
  /** Where the files would be written. */
  dir: string;
  fetched: Array<{ url: string; error?: string; source?: 'network' | 'cache' }>;
}

/** Which kind of node may feed which kind of slot: the slot's own kind, nothing else. */
export const NODE_FEEDS: Record<ConfigNodeKind, SlotKind | null> = { link: 'link', rules: 'rules', text: 'text', config: null };

export function defaultData(kind: ConfigNodeKind): ConfigDataByKind[ConfigNodeKind] {
  switch (kind) {
    case 'link': return { name: 'Subscription link', url: '', format: 'singbox', prefix: '', stripEmoji: false };
    case 'rules': return { name: 'Rules', text: '' };
    case 'text': return { name: 'Text', text: '' };
    case 'config': return { name: 'Config', template: '', out: 'config.txt' };
  }
}

export function newTemplate(existing: Template[]): Template {
  let n = existing.length + 1;
  while (existing.some(t => t.name === `template-${n}`)) n++;
  return { name: `template-${n}`, format: 'clash', body: '', slots: [] };
}

export function newSlot(existing: Slot[]): Slot {
  let n = existing.length + 1;
  while (existing.some(s => s.name === `slot_${n}`)) n++;
  return { name: `slot_${n}`, kind: 'text', default: '' };
}

const SLOT_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Why `name` cannot be the name of the template currently called `current`, or '' when it can (the backend refuses the same names). */
export function templateNameError(name: string, templates: Template[], current: string): string {
  if (name.trim() === '') return 'A template needs a name';
  if (name !== current && templates.some(t => t.name === name)) return `Another template is already called "${name}"`;
  return '';
}

/** Why `name` cannot be the name of the slot currently called `current`, or '' when it can. It is used as `.Slots.<name>`. */
export function slotNameError(name: string, slots: Slot[], current: string): string {
  if (!SLOT_NAME.test(name)) return 'Use letters, digits and _, not starting with a digit (it is used as .Slots.name)';
  if (name !== current && slots.some(s => s.name === name)) return `Another slot is already called "${name}"`;
  return '';
}

export function formatRewrites(rules?: URLRewrite[]): string {
  return (rules ?? []).map(r => `${r.from} -> ${r.to}`).join('\n');
}

export function parseRewrites(text: string): { rewrites?: URLRewrite[]; error?: string } {
  const out: URLRewrite[] = [];
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const arrow = line.indexOf('->');
    if (arrow < 0) return { error: 'Use "from -> to" on each line' };
    const from = line.slice(0, arrow).trim();
    const to = line.slice(arrow + 2).trim();
    if (!from) return { error: 'Pattern before "->" cannot be empty' };
    out.push({ from, to });
  }
  return { rewrites: out.length > 0 ? out : undefined };
}
