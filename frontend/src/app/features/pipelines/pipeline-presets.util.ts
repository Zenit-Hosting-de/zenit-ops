import { DeployProfile, DirEntry, LayerConfig, Workspace } from '../../core/models';

export interface ResolvedPresetPaths {
  hub: string;
  backend: string;
  frontend: string;
  daemon: string;
  uiLib: string;
}

export type PipelinePresetKind =
  | 'steuerer-hub'
  | 'antigravity-4'
  | 'antigravity-browser-qa'
  | 'default-multi-repo';

export interface PipelinePresetDefinition {
  kind: PipelinePresetKind;
  label: string;
  startLayer: string;
  successMessage?: string;
}

export const PIPELINE_PRESET_DEFINITIONS: Record<PipelinePresetKind, PipelinePresetDefinition> = {
  'steuerer-hub': {
    kind: 'steuerer-hub',
    label: 'Multi-Repo Hub-&-Spoke (Hub → 4 isolierte Repos)',
    startLayer: 'steuerer',
    successMessage:
      'Multi-Repo Hub-&-Spoke Preset angewendet: steuerer → backend, frontend (↔ ui-lib), daemon, ui-lib.',
  },
  'antigravity-4': {
    kind: 'antigravity-4',
    label: '4 Agenten (Direkt: Backend → FE/Service)',
    startLayer: 'backend',
    successMessage: '4-Agenten-Preset (Direkt: Backend → FE/Service) angewendet.',
  },
  'antigravity-browser-qa': {
    kind: 'antigravity-browser-qa',
    label: '5 Agenten + Browser QA',
    startLayer: 'backend',
    successMessage: '5-Agenten-Preset (inkl. Browser QA-Test-Agent) angewendet.',
  },
  'default-multi-repo': {
    kind: 'default-multi-repo',
    label: '4 Agenten (Workspace-Standard-Provider)',
    startLayer: 'backend',
  },
};

export function computeCommonParentPath(candidates: string[]): string {
  const absPaths = candidates
    .map((p) => (p ?? '').trim())
    .filter((p) => p.startsWith('/') || /^[A-Za-z]:[\\/]/.test(p));
  if (absPaths.length < 2) return '';
  const sep = absPaths[0].includes('\\') ? '\\' : '/';
  const parents = absPaths.map((p) => {
    const clean = p.replace(/[\\/]+$/, '');
    const idx = clean.lastIndexOf(sep);
    return idx > 0 ? clean.slice(0, idx) : '';
  });
  let common = parents[0];
  for (let i = 1; i < parents.length; i++) {
    while (common && parents[i] !== common && !parents[i].startsWith(common + sep)) {
      const idx = common.lastIndexOf(sep);
      common = idx > 0 ? common.slice(0, idx) : '';
    }
  }
  if (!common || common === '/' || /^[A-Za-z]:$/.test(common)) return '';
  return common;
}

/**
 * Resolves actual repository paths for preset roles by:
 * 1. Preserving existing configured layer paths for matching roles (e.g. from the Multi-Repo Wizard),
 * 2. Matching collected sibling/child directories & registered workspaces by role keywords and tech stack,
 * 3. Falling back to sensible relative defaults only if no matching directory is found.
 */
export function resolvePresetPathsFromEntries(
  ws: Pick<Workspace, 'path'>,
  existing: LayerConfig[],
  dirEntries: DirEntry[],
): ResolvedPresetPaths {
  const normalize = (s: string): string => s.toLowerCase().replace(/[^a-z0-9]+/g, '');
  const isPlaceholder = (p: string): boolean => {
    const trimmed = (p ?? '').trim();
    return (
      !trimmed ||
      trimmed === '../frontend' ||
      trimmed === '../daemon' ||
      trimmed === '../ui-lib'
    );
  };

  const matchExistingLayer = (role: string, idHints: string[]): string => {
    const found = existing.find((l) => {
      const lr = (l.role ?? '').toLowerCase();
      const lid = (l.id ?? '').toLowerCase();
      return (lr === role || idHints.includes(lid)) && !isPlaceholder(l.path);
    });
    return found?.path?.trim() ?? '';
  };

  const matchDirectory = (
    keywords: string[],
    preferredStacks: string[],
    excludePath: string,
  ): string => {
    let bestPath = '';
    let bestScore = 0;
    for (const entry of dirEntries) {
      if (excludePath && entry.path === excludePath) continue;
      const norm = normalize(entry.name);
      let score = 0;
      for (let i = 0; i < keywords.length; i++) {
        const kw = keywords[i];
        if (norm === kw) {
          score = Math.max(score, i === 0 ? 100 : 85);
        } else if (kw.length > 2 && norm.endsWith(kw)) {
          score = Math.max(score, 70);
        } else if (kw.length > 2 && norm.includes(kw)) {
          score = Math.max(score, 55);
        }
      }
      if (score === 0) continue;
      if (entry.isGitRepo) score += 10;
      if (preferredStacks.some((s) => (entry.techStack ?? []).includes(s))) {
        score += 15;
      }
      if (score > bestScore) {
        bestScore = score;
        bestPath = entry.path;
      }
    }
    return bestPath;
  };

  const backendPath =
    matchExistingLayer('backend', ['backend', 'api', 'server']) ||
    matchDirectory(['backend', 'api', 'server'], ['Go', 'Node.js'], '') ||
    '.';
  const backendResolved = backendPath === '.' ? ws.path : backendPath;

  const frontendPath =
    matchExistingLayer('frontend', ['frontend', 'web', 'client']) ||
    matchDirectory(
      ['frontend', 'web', 'panel', 'client', 'app'],
      ['Angular', 'Node.js'],
      backendResolved,
    ) ||
    '../frontend';

  const daemonPath =
    matchExistingLayer('daemon', ['daemon', 'worker', 'service', 'agent']) ||
    matchDirectory(
      ['daemon', 'worker', 'nodeagent', 'agent', 'service'],
      ['Go', 'Rust', 'Node.js'],
      backendResolved,
    ) ||
    '../daemon';

  const uiLibPath =
    matchExistingLayer('ui-lib', ['ui-lib', 'design-system', 'ui']) ||
    matchDirectory(
      ['uilib', 'designsystem', 'components', 'ui'],
      ['Angular', 'Node.js'],
      backendResolved,
    ) ||
    '../ui-lib';

  const hubPath =
    matchExistingLayer('orchestrator', ['steuerer', 'hub', 'orchestrator']) ||
    computeCommonParentPath([backendResolved, frontendPath, daemonPath, uiLibPath]) ||
    ws.path ||
    '.';

  return {
    hub: hubPath,
    backend: backendPath,
    frontend: frontendPath,
    daemon: daemonPath,
    uiLib: uiLibPath,
  };
}

export function applyAutoDetectedPaths(
  current: LayerConfig[],
  resolved: ResolvedPresetPaths,
): { layers: LayerConfig[]; updatedCount: number } {
  let updatedCount = 0;
  const layers = current.map((layer) => {
    const role = (layer.role ?? '').toLowerCase();
    const id = (layer.id ?? '').toLowerCase();
    let candidate = layer.path;
    if (role === 'orchestrator' || id === 'steuerer' || id === 'hub') {
      candidate = resolved.hub;
    } else if (role === 'frontend' || role === 'qa-browser' || id.includes('front')) {
      candidate = resolved.frontend;
    } else if (role === 'daemon' || id.includes('daemon') || id.includes('worker')) {
      candidate = resolved.daemon;
    } else if (role === 'ui-lib' || id.includes('ui')) {
      candidate = resolved.uiLib;
    } else if (role === 'backend' || id.includes('back')) {
      candidate = resolved.backend;
    }
    if (candidate && candidate !== layer.path) {
      updatedCount++;
      return { ...layer, path: candidate };
    }
    return layer;
  });
  return { layers, updatedCount };
}

/**
 * 1-Click Multi-Repo Hub-&-Spoke Preset:
 * - steuerer (Read-Only Hub Orchestrator) analyzes across all 4 repos & distributes targeted subtasks in parallel
 * - backend, daemon, ui-lib NEVER communicate directly with each other (canRequest: ["steuerer"])
 * - ONLY explicit exception: frontend <-> ui-lib (frontend canRequest: ["ui-lib", "steuerer"])
 */
export function buildSteuererHubPreset(paths: ResolvedPresetPaths): LayerConfig[] {
  return [
    {
      id: 'steuerer',
      name: 'Hub Orchestrator',
      role: 'orchestrator',
      agentProfile: 'architect',
      access: 'read-only',
      rolePrompt:
        'Du bist der zentrale Hub Orchestrator (Steuerer). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle 4 Repos (backend, frontend, daemon, ui-lib) und verteilst fokussierte Teilaufträge als JSON-Plan (irrelevante Repos mit skip=true markieren). Die 4 Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme: frontend ↔ ui-lib) — jede andere Cross-Repo-Abstimmung vermittelst ausschließlich du.',
      path: paths.hub,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: '',
      contractFile: '',
      watchPatterns: [],
      triggerOnlyOnContractChange: false,
      useWorktree: false,
      triggers: ['backend', 'frontend', 'daemon', 'ui-lib'],
      canRequest: ['backend', 'frontend', 'daemon', 'ui-lib'],
      requireApproval: false,
      autoBranchPrefix: '',
      maxHops: 6,
    },
    {
      id: 'backend',
      name: 'Backend',
      role: 'backend',
      access: 'worktree-write',
      rolePrompt:
        'Du bist der isolierte Backend-API-Agent. Arbeite ausschließlich im Backend-Repository, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit frontend, daemon oder ui-lib — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.',
      path: paths.backend,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: [
        'api/',
        'internal/server/',
        'routes/',
        'handlers/',
        'dto/',
        'proto/',
        'openapi',
        'swagger',
        'CONTRACTS.md',
      ],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['steuerer'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 6,
    },
    {
      id: 'frontend',
      name: 'Frontend',
      role: 'frontend',
      access: 'worktree-write',
      rolePrompt:
        'Du bist der Frontend-Agent. Arbeite isoliert im Frontend-Repo, binde Backend-APIs typsicher an und halte dich strikt an das Design-System & CSS-Tokens. Einzige erlaubte direkte Repo-Kommunikation ist ui-lib (TARGET_LAYER: ui-lib); für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Hub Orchestrator (TARGET_LAYER: steuerer).',
      path: paths.frontend,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'npm run build',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['ui-lib', 'steuerer'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 6,
    },
    {
      id: 'daemon',
      name: 'Service / Daemon',
      role: 'daemon',
      access: 'worktree-write',
      rolePrompt:
        'Du bist der isolierte Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls stabil & getestet. Kommuniziere NIEMALS direkt mit backend, frontend oder ui-lib — melde Rückfragen oder API-Änderungsbedarf ausschließlich an TARGET_LAYER: steuerer.',
      path: paths.daemon,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['steuerer'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 6,
    },
    {
      id: 'ui-lib',
      name: 'UI Library',
      role: 'ui-lib',
      access: 'worktree-write',
      rolePrompt:
        'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün. Kommuniziere nicht direkt mit backend oder daemon — nutze bei Rückfragen TARGET_LAYER: steuerer.',
      path: paths.uiLib,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'npm run build:lib',
      contractFile: 'README.md',
      watchPatterns: ['src/', 'styles/', 'README.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['steuerer'],
      requireApproval: true,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 6,
    },
  ];
}

/**
 * 1-Click Direct Multi-Repo (4 Agents) Preset:
 * - backend  -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
 * - frontend -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["ui-lib"]
 * - ui-lib   -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
 * - daemon   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
 */
export function buildAntigravityNeonHydrogenPreset(paths: ResolvedPresetPaths): LayerConfig[] {
  return [
    {
      id: 'backend',
      name: 'Backend',
      role: 'backend',
      rolePrompt:
        'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
      path: paths.backend,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: [
        'api/',
        'internal/server/',
        'routes/',
        'handlers/',
        'dto/',
        'proto/',
        'openapi',
        'swagger',
        'CONTRACTS.md',
      ],
      triggerOnlyOnContractChange: true,
      useWorktree: true,
      triggers: ['frontend', 'daemon'],
      canRequest: [],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'frontend',
      name: 'Frontend',
      role: 'frontend',
      rolePrompt:
        'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
      path: paths.frontend,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'npm run build',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['ui-lib'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'ui-lib',
      name: 'UI Library',
      role: 'ui-lib',
      rolePrompt:
        'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
      path: paths.uiLib,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'npm run build:lib',
      contractFile: 'README.md',
      watchPatterns: ['src/', 'styles/', 'README.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: [],
      requireApproval: true,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'daemon',
      name: 'Service / Daemon',
      role: 'daemon',
      rolePrompt:
        'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
      path: paths.daemon,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['backend'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
  ];
}

/**
 * 1-Click Direct Multi-Repo + Browser QA (5 Agents) Preset:
 * - backend    -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggers ["frontend", "daemon"]
 * - frontend   -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), triggers ["qa-browser"], canRequest ["ui-lib"]
 * - qa-browser -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), triggered by frontend, E2E Browser QA via MCP
 * - ui-lib     -> antigravity / gemini-4-neon (high, retry: gemini-4-neon-xhigh), requireApproval: true
 * - daemon     -> antigravity / gemini-4-hydrogen (high, retry: gemini-4-neon), canRequest ["backend"]
 */
export function buildAntigravityWithBrowserQAPreset(paths: ResolvedPresetPaths): LayerConfig[] {
  return [
    {
      id: 'backend',
      name: 'Backend',
      role: 'backend',
      rolePrompt:
        'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
      path: paths.backend,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: [
        'api/',
        'internal/server/',
        'routes/',
        'handlers/',
        'dto/',
        'proto/',
        'openapi',
        'swagger',
        'CONTRACTS.md',
      ],
      triggerOnlyOnContractChange: true,
      useWorktree: true,
      triggers: ['frontend', 'daemon'],
      canRequest: [],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'frontend',
      name: 'Frontend',
      role: 'frontend',
      rolePrompt:
        'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
      path: paths.frontend,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'npm run build',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: ['qa-browser'],
      canRequest: ['ui-lib'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'qa-browser',
      name: 'Browser QA-Agent',
      role: 'qa-browser',
      rolePrompt:
        'Du bist der autonome Browser QA-Test-Agent. Verifiziere die laufende Frontend-UI End-to-End mithilfe der Browser-MCP-Tools zenit_browser_navigate, zenit_browser_dom, zenit_browser_test und zenit_browser_console: navigiere relevante Routen, prüfe DOM-Struktur und Sichtbarkeit der neuen UI-Elemente, führe interaktive E2E-Testschritte aus und stelle sicher, dass zenit_browser_console keine Laufzeit- oder Netzwerkfehler meldet. Dokumentiere das Ergebnis als klaren PASS/FAIL-Bericht und melde bei reproduzierbaren UI-Fehlern STATUS: NEEDS_UPSTREAM an frontend.',
      path: paths.frontend,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: '',
      contractFile: 'CONTRACTS.md',
      watchPatterns: [],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['frontend'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'ui-lib',
      name: 'UI Library',
      role: 'ui-lib',
      rolePrompt:
        'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
      path: paths.uiLib,
      provider: 'antigravity',
      model: 'gemini-4-neon',
      effort: 'high',
      retryModel: 'gemini-4-neon-xhigh',
      postHook: 'npm run build:lib',
      contractFile: 'README.md',
      watchPatterns: ['src/', 'styles/', 'README.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: [],
      requireApproval: true,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'daemon',
      name: 'Service / Daemon',
      role: 'daemon',
      rolePrompt:
        'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
      path: paths.daemon,
      provider: 'antigravity',
      model: 'gemini-4-hydrogen',
      effort: 'high',
      retryModel: 'gemini-4-neon',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['backend'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
  ];
}

/**
 * 1-Click Default Multi-Repo 4-Agent Workflow Preset (Workspace Default Provider):
 * - backend  -> triggers ["frontend", "daemon"] in TRUE PARALLEL on API/contract change (NO ui-lib!)
 * - frontend -> canRequest ["ui-lib", "backend"] (ONLY frontend depends on ui-lib!)
 * - daemon   -> canRequest ["backend"] (runs parallel with frontend, NO ui-lib!)
 * - ui-lib   -> requireApproval: true, isolated feature branch & worktree
 */
export function buildDefaultMultiRepoPreset(paths: ResolvedPresetPaths): LayerConfig[] {
  return [
    {
      id: 'backend',
      name: 'Backend',
      role: 'backend',
      rolePrompt:
        'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder ui-lib-Code zu.',
      path: paths.backend,
      provider: '',
      model: '',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: [
        'api/',
        'internal/server/',
        'routes/',
        'handlers/',
        'dto/',
        'proto/',
        'openapi',
        'swagger',
        'CONTRACTS.md',
      ],
      triggerOnlyOnContractChange: true,
      useWorktree: true,
      triggers: ['frontend', 'daemon'],
      canRequest: [],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'frontend',
      name: 'Frontend',
      role: 'frontend',
      rolePrompt:
        'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an ui-lib.',
      path: paths.frontend,
      provider: '',
      model: '',
      postHook: 'npm run build',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['src/app/core/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['ui-lib', 'backend'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'daemon',
      name: 'Service / Daemon',
      role: 'daemon',
      rolePrompt:
        'Du bist der Service-/Daemon-Agent. Halte Protokolle, Events und API-Calls synchron mit dem Backend, achte auf Stabilität & Tests. Keine Abhängigkeit zu ui-lib.',
      path: paths.daemon,
      provider: '',
      model: '',
      postHook: 'go test ./...',
      contractFile: 'CONTRACTS.md',
      watchPatterns: ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: ['backend'],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
    {
      id: 'ui-lib',
      name: 'UI Library',
      role: 'ui-lib',
      rolePrompt:
        'Du bist der Maintainer der UI Library. Implementiere angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder CSS-Overrides), dokumentiere Exports und baue die Library grün.',
      path: paths.uiLib,
      provider: '',
      model: '',
      postHook: 'npm run build:lib',
      contractFile: 'README.md',
      watchPatterns: ['src/', 'styles/', 'README.md'],
      triggerOnlyOnContractChange: false,
      useWorktree: true,
      triggers: [],
      canRequest: [],
      requireApproval: true,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    },
  ];
}

export function buildPresetByKind(
  kind: PipelinePresetKind,
  paths: ResolvedPresetPaths,
): LayerConfig[] {
  switch (kind) {
    case 'steuerer-hub':
      return buildSteuererHubPreset(paths);
    case 'antigravity-4':
      return buildAntigravityNeonHydrogenPreset(paths);
    case 'antigravity-browser-qa':
      return buildAntigravityWithBrowserQAPreset(paths);
    case 'default-multi-repo':
      return buildDefaultMultiRepoPreset(paths);
  }
}

export function buildQuickWorkerUpdate(
  current: LayerConfig[],
  hub: LayerConfig | null,
): { layers: LayerConfig[]; worker: LayerConfig; targetName: string } {
  let idx = 1;
  while (current.some((l) => l.id === `worker-${idx}`)) {
    idx++;
  }
  const newId = `worker-${idx}`;
  const backendLayer = current.find((l) => l.role === 'backend' || l.id === 'backend');
  const parentLayer = hub ?? backendLayer;

  const worker: LayerConfig = {
    id: newId,
    name: `Worker ${idx}`,
    role: 'worker',
    access: 'worktree-write',
    rolePrompt: hub
      ? `Du bist ein isolierter Background-Worker-Agent. Halte Jobs, Queues und Protokolle sauber & getestet. Kommuniziere NIEMALS direkt mit anderen Repos — melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: ${hub.id}.`
      : 'Du bist ein paralleler Background-Worker-Agent. Halte Jobs, Queues und API-Payloads konsistent zum Backend-Contract und sichere alle Änderungen mit Tests ab.',
    path: `../zenit-${newId}`,
    provider: '',
    model: '',
    postHook: 'go test ./...',
    contractFile: 'CONTRACTS.md',
    watchPatterns: ['CONTRACTS.md'],
    triggerOnlyOnContractChange: false,
    useWorktree: true,
    triggers: [],
    canRequest: parentLayer ? [parentLayer.id] : [],
    requireApproval: false,
    autoBranchPrefix: 'feat/agent-',
    maxHops: hub ? 6 : 2,
  };

  const layers = current.map((l) => {
    if (parentLayer && l.id === parentLayer.id) {
      const nextTriggers = l.triggers.includes(newId) ? l.triggers : [...l.triggers, newId];
      const nextCanRequest =
        hub && l.id === hub.id && !l.canRequest.includes(newId)
          ? [...l.canRequest, newId]
          : l.canRequest;
      return { ...l, triggers: nextTriggers, canRequest: nextCanRequest };
    }
    return l;
  });
  layers.push(worker);

  return {
    layers,
    worker,
    targetName: parentLayer?.name ?? 'Pipeline',
  };
}

export function buildDeployProfilePreset(kind: 'prod-ci' | 'prod-tag' | 'webhook'): DeployProfile {
  if (kind === 'prod-ci') {
    return {
      environment: 'prod',
      mode: 'gitlab-ci',
      targetBranch: 'main',
      autoMerge: true,
      autoTrigger: false,
      requireApproval: true,
    };
  }
  if (kind === 'prod-tag') {
    return {
      environment: 'prod',
      mode: 'release-tag',
      targetBranch: 'main',
      autoMerge: true,
      autoTrigger: false,
      requireApproval: true,
    };
  }
  return {
    environment: 'prod',
    mode: 'webhook',
    targetBranch: 'main',
    target: '',
    autoTrigger: false,
    requireApproval: false,
  };
}
