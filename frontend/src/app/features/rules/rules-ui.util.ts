import type { ZBadgeStatus } from 'zenit-ui';
import type { PolicyConfig, RuleFile, RuleItem } from '../../core/models';

export type RulesTab = 'policies' | 'files' | 'memory';
export type RuleSeverity = RuleItem['severity'];
export type ResponseLanguage = PolicyConfig['responseLanguage'];
export type CommitStyle = PolicyConfig['commitStyle'];

export interface RuleCategoryOption {
  readonly value: string;
  readonly label: string;
}

export interface RuleSeverityOption {
  readonly value: RuleSeverity;
  readonly label: string;
}

export interface CustomRuleDraft {
  readonly title: string;
  readonly category: string;
  readonly severity: RuleSeverity;
  readonly instruction: string;
}

export const DEFAULT_PROTECTED_PATHS: readonly string[] = ['.env', '.git/', 'secrets/'];
export const DEFAULT_BLOCKED_COMMANDS: readonly string[] = ['rm -rf /', 'git push --force'];

export const RULE_CATEGORY_OPTIONS: readonly RuleCategoryOption[] = [
  { value: 'architecture', label: 'Architektur' },
  { value: 'security', label: 'Sicherheit' },
  { value: 'code-quality', label: 'Code-Qualität' },
  { value: 'testing', label: 'Testing' },
  { value: 'git', label: 'Git' },
  { value: 'custom', label: 'Sonstiges' },
];

export const RULE_SEVERITY_OPTIONS: readonly RuleSeverityOption[] = [
  { value: 'must', label: 'MUSS (hart)' },
  { value: 'should', label: 'SOLL (Empfehlung)' },
];

export const MEMORY_CATEGORY_OPTIONS: readonly string[] = [
  'Architektur',
  'API-Contract',
  'Build & Tests',
  'UI / Design-System',
  'Infrastruktur / SSH',
];

export function createDefaultPolicy(): PolicyConfig {
  return {
    protectClaudeFiles: true,
    enforceSpoc: true,
    responseLanguage: 'de',
    commitStyle: 'conventional',
    requireTestsBeforeDone: true,
    requireHandoffUpdate: true,
    allowDirectPush: false,
    protectedPaths: [...DEFAULT_PROTECTED_PATHS],
    blockedCommands: [...DEFAULT_BLOCKED_COMMANDS],
    customRules: [],
  };
}

export function isRulesTab(value: string): value is RulesTab {
  return value === 'policies' || value === 'files' || value === 'memory';
}

export function isResponseLanguage(value: string): value is ResponseLanguage {
  return value === 'de' || value === 'en';
}

export function isCommitStyle(value: string): value is CommitStyle {
  return value === 'conventional' || value === 'freeform';
}

export function formatRulesPageSubtitle(workspace: { name: string } | null | undefined): string {
  return workspace
    ? `Einstellbare Guardrails, Verbote & .agent/rules/*.md für ${workspace.name}`
    : 'Agent-Regeln, Sicherheits-Guardrails und Markdown-Regeldateien verwalten';
}

export function formatCsvList(items: readonly string[] | null | undefined): string {
  return (items ?? []).join(', ');
}

export function splitCsvList(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

export function ruleSeverityBadgeStatus(severity: RuleSeverity): ZBadgeStatus {
  return severity === 'must' ? 'warning' : 'neutral';
}

export function ruleSeverityLabel(severity: RuleSeverity): string {
  return severity === 'must' ? 'MUSS' : 'SOLL';
}

export function hasRuleById(rules: readonly RuleItem[], id: string): boolean {
  return rules.some((r) => r.id === id);
}

export function addPresetRule(rules: readonly RuleItem[], preset: RuleItem): RuleItem[] {
  if (hasRuleById(rules, preset.id)) {
    return [...rules];
  }
  return [...rules, { ...preset, enabled: true }];
}

export function createCustomRule(draft: CustomRuleDraft, nowMs = Date.now()): RuleItem | null {
  const title = draft.title.trim();
  const instruction = draft.instruction.trim();
  if (!title || !instruction) {
    return null;
  }
  return {
    id: 'rule-' + nowMs.toString(36),
    title,
    category: draft.category,
    severity: draft.severity,
    enabled: true,
    instruction,
  };
}

export function toggleRuleAt(rules: readonly RuleItem[], index: number, enabled: boolean): RuleItem[] {
  return rules.map((r, i) => (i === index ? { ...r, enabled } : r));
}

export function removeRuleById(rules: readonly RuleItem[], id: string): RuleItem[] {
  return rules.filter((r) => r.id !== id);
}

export function buildPolicySavePayload(
  policy: PolicyConfig,
  protectedPathsText: string,
  blockedCommandsText: string,
): PolicyConfig {
  return {
    ...policy,
    protectedPaths: splitCsvList(protectedPathsText),
    blockedCommands: splitCsvList(blockedCommandsText),
  };
}

export function normalizeRuleFileName(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) {
    return null;
  }
  return trimmed.endsWith('.md') ? trimmed : `${trimmed}.md`;
}

export function createRuleFileDraft(rawName: string): RuleFile | null {
  const name = normalizeRuleFileName(rawName);
  if (!name) {
    return null;
  }
  const template = `# ${name.replace('.md', '')}\n\n- Definiere hier verbindliche Projektregeln für alle Agenten.\n`;
  return {
    name,
    path: `.agent/rules/${name}`,
    content: template,
    protected: false,
  };
}

export function resolveSelectedRuleFile(files: readonly RuleFile[], currentName: string): RuleFile | null {
  if (files.length === 0) {
    return null;
  }
  return files.find((f) => f.name === currentName) ?? files[0];
}

export function isSaveShortcut(event: Pick<KeyboardEvent, 'ctrlKey' | 'metaKey' | 'key'>): boolean {
  return (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's';
}

export function isSubmitShortcut(event: Pick<KeyboardEvent, 'ctrlKey' | 'metaKey' | 'key'>): boolean {
  return (event.ctrlKey || event.metaKey) && event.key === 'Enter';
}
