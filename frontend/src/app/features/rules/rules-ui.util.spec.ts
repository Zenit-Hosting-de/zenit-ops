import { describe, expect, it } from 'vitest';
import type { RuleFile, RuleItem } from '../../core/models';
import {
  DEFAULT_BLOCKED_COMMANDS,
  DEFAULT_PROTECTED_PATHS,
  MEMORY_CATEGORY_OPTIONS,
  RULE_CATEGORY_OPTIONS,
  RULE_SEVERITY_OPTIONS,
  addPresetRule,
  buildPolicySavePayload,
  createCustomRule,
  createDefaultPolicy,
  createRuleFileDraft,
  formatCsvList,
  formatRulesPageSubtitle,
  hasRuleById,
  isCommitStyle,
  isResponseLanguage,
  isRulesTab,
  isSaveShortcut,
  isSubmitShortcut,
  normalizeRuleFileName,
  removeRuleById,
  resolveSelectedRuleFile,
  ruleSeverityBadgeStatus,
  ruleSeverityLabel,
  splitCsvList,
  toggleRuleAt,
} from './rules-ui.util';

function makeRule(overrides: Partial<RuleItem> = {}): RuleItem {
  return {
    id: 'preset-1',
    title: 'Keine Secrets committen',
    category: 'security',
    severity: 'must',
    enabled: true,
    instruction: 'Niemals Tokens oder Passwörter im Repo speichern.',
    ...overrides,
  };
}

function makeRuleFile(overrides: Partial<RuleFile> = {}): RuleFile {
  return {
    name: '10-zenit-ops-policies.md',
    path: '.agent/rules/10-zenit-ops-policies.md',
    content: 'rule content',
    protected: true,
    ...overrides,
  };
}

describe('rules-ui.util', () => {
  describe('defaults and option catalogs', () => {
    it('creates isolated default policies matching expected guardrails', () => {
      const a = createDefaultPolicy();
      const b = createDefaultPolicy();

      expect(a).toEqual({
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
      });

      a.protectedPaths.push('custom/');
      a.blockedCommands.push('sudo rm');
      a.customRules.push(makeRule());

      expect(b.protectedPaths).toEqual([...DEFAULT_PROTECTED_PATHS]);
      expect(b.blockedCommands).toEqual([...DEFAULT_BLOCKED_COMMANDS]);
      expect(b.customRules).toEqual([]);
    });

    it('exposes the expected category, severity, and memory options', () => {
      expect(RULE_CATEGORY_OPTIONS.map((o) => o.value)).toEqual([
        'architecture',
        'security',
        'code-quality',
        'testing',
        'git',
        'custom',
      ]);
      expect(RULE_SEVERITY_OPTIONS).toEqual([
        { value: 'must', label: 'MUSS (hart)' },
        { value: 'should', label: 'SOLL (Empfehlung)' },
      ]);
      expect(MEMORY_CATEGORY_OPTIONS).toEqual([
        'Architektur',
        'API-Contract',
        'Build & Tests',
        'UI / Design-System',
        'Infrastruktur / SSH',
      ]);
    });
  });

  describe('type guards and display formatting', () => {
    it('validates tab, language, and commit style values', () => {
      expect(isRulesTab('policies')).toBe(true);
      expect(isRulesTab('files')).toBe(true);
      expect(isRulesTab('memory')).toBe(true);
      expect(isRulesTab('other')).toBe(false);

      expect(isResponseLanguage('de')).toBe(true);
      expect(isResponseLanguage('en')).toBe(true);
      expect(isResponseLanguage('fr')).toBe(false);

      expect(isCommitStyle('conventional')).toBe(true);
      expect(isCommitStyle('freeform')).toBe(true);
      expect(isCommitStyle('gitmoji')).toBe(false);
    });

    it('formats subtitle for selected and missing workspace', () => {
      expect(formatRulesPageSubtitle({ name: 'zenit-ops' })).toBe(
        'Einstellbare Guardrails, Verbote & .agent/rules/*.md für zenit-ops',
      );
      expect(formatRulesPageSubtitle(null)).toBe(
        'Agent-Regeln, Sicherheits-Guardrails und Markdown-Regeldateien verwalten',
      );
      expect(formatRulesPageSubtitle(undefined)).toBe(
        'Agent-Regeln, Sicherheits-Guardrails und Markdown-Regeldateien verwalten',
      );
    });

    it('maps rule severity to badge status and German labels', () => {
      expect(ruleSeverityBadgeStatus('must')).toBe('warning');
      expect(ruleSeverityBadgeStatus('should')).toBe('neutral');
      expect(ruleSeverityLabel('must')).toBe('MUSS');
      expect(ruleSeverityLabel('should')).toBe('SOLL');
    });

    it('formats and parses comma-separated lists', () => {
      expect(formatCsvList(['.env', '.git/', 'secrets/'])).toBe('.env, .git/, secrets/');
      expect(formatCsvList(undefined)).toBe('');
      expect(formatCsvList(null)).toBe('');
      expect(splitCsvList(' .env, , .git/ , secrets/ ')).toEqual(['.env', '.git/', 'secrets/']);
      expect(splitCsvList('   ')).toEqual([]);
    });
  });

  describe('policy rule collection helpers', () => {
    it('detects and adds preset rules without duplicates and enables them', () => {
      const existing = [makeRule({ id: 'preset-a', enabled: false })];
      expect(hasRuleById(existing, 'preset-a')).toBe(true);
      expect(hasRuleById(existing, 'preset-b')).toBe(false);

      const skipped = addPresetRule(existing, makeRule({ id: 'preset-a', enabled: true }));
      expect(skipped).toEqual(existing);
      expect(skipped).not.toBe(existing);

      const preset = makeRule({ id: 'preset-b', enabled: false });
      const updated = addPresetRule(existing, preset);
      expect(updated).toHaveLength(2);
      expect(updated[1].enabled).toBe(true);
      expect(preset.enabled).toBe(false);
    });

    it('creates trimmed custom rules and rejects blank title or instruction', () => {
      expect(
        createCustomRule({ title: '   ', category: 'git', severity: 'must', instruction: 'Test' }, 1000),
      ).toBeNull();
      expect(
        createCustomRule({ title: 'Valid', category: 'git', severity: 'must', instruction: '  ' }, 1000),
      ).toBeNull();

      const now = 1700000000000;
      expect(
        createCustomRule(
          {
            title: '  Keine CDN-Fonts  ',
            category: 'security',
            severity: 'should',
            instruction: '  Lokal bundlen.  ',
          },
          now,
        ),
      ).toEqual({
        id: 'rule-' + now.toString(36),
        title: 'Keine CDN-Fonts',
        category: 'security',
        severity: 'should',
        enabled: true,
        instruction: 'Lokal bundlen.',
      });
    });

    it('toggles a rule by index and removes a rule by id immutably', () => {
      const rules = [makeRule({ id: 'r1', enabled: true }), makeRule({ id: 'r2', enabled: false })];
      const toggled = toggleRuleAt(rules, 1, true);
      expect(toggled[0].enabled).toBe(true);
      expect(toggled[1].enabled).toBe(true);
      expect(rules[1].enabled).toBe(false);

      const removed = removeRuleById(rules, 'r1');
      expect(removed.map((r) => r.id)).toEqual(['r2']);
      expect(rules).toHaveLength(2);
    });

    it('builds policy save payload with parsed CSV lists', () => {
      const policy = createDefaultPolicy();
      const payload = buildPolicySavePayload(
        policy,
        '.env, certs/ , ',
        'rm -rf /, DROP TABLE',
      );

      expect(payload.protectedPaths).toEqual(['.env', 'certs/']);
      expect(payload.blockedCommands).toEqual(['rm -rf /', 'DROP TABLE']);
      expect(payload.responseLanguage).toBe('de');
    });
  });

  describe('rule file helpers', () => {
    it('normalizes rule filenames and builds template drafts', () => {
      expect(normalizeRuleFileName('   ')).toBeNull();
      expect(normalizeRuleFileName('20-project')).toBe('20-project.md');
      expect(normalizeRuleFileName(' 20-project.md ')).toBe('20-project.md');

      expect(createRuleFileDraft('')).toBeNull();
      expect(createRuleFileDraft('20-custom')).toEqual({
        name: '20-custom.md',
        path: '.agent/rules/20-custom.md',
        content: '# 20-custom\n\n- Definiere hier verbindliche Projektregeln für alle Agenten.\n',
        protected: false,
      });
    });

    it('resolves selected rule file with fallback to the first entry', () => {
      const f1 = makeRuleFile({ name: '01-core.md' });
      const f2 = makeRuleFile({ name: '20-custom.md', protected: false });

      expect(resolveSelectedRuleFile([], '01-core.md')).toBeNull();
      expect(resolveSelectedRuleFile([f1, f2], '20-custom.md')).toBe(f2);
      expect(resolveSelectedRuleFile([f1, f2], 'missing.md')).toBe(f1);
    });
  });

  describe('keyboard shortcut helpers', () => {
    it('detects Ctrl/Cmd+S save shortcuts case-insensitively', () => {
      expect(isSaveShortcut({ ctrlKey: true, metaKey: false, key: 's' })).toBe(true);
      expect(isSaveShortcut({ ctrlKey: false, metaKey: true, key: 'S' })).toBe(true);
      expect(isSaveShortcut({ ctrlKey: false, metaKey: false, key: 's' })).toBe(false);
      expect(isSaveShortcut({ ctrlKey: true, metaKey: false, key: 'Enter' })).toBe(false);
    });

    it('detects Ctrl/Cmd+Enter submit shortcuts', () => {
      expect(isSubmitShortcut({ ctrlKey: true, metaKey: false, key: 'Enter' })).toBe(true);
      expect(isSubmitShortcut({ ctrlKey: false, metaKey: true, key: 'Enter' })).toBe(true);
      expect(isSubmitShortcut({ ctrlKey: false, metaKey: false, key: 'Enter' })).toBe(false);
      expect(isSubmitShortcut({ ctrlKey: true, metaKey: false, key: 's' })).toBe(false);
    });
  });
});
