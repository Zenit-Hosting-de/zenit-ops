import { ZBadgeStatus, ZSegmentOption } from 'zenit-ui';
import { DirEntry, LayerConfig, ProviderStatus } from '../../core/models';

export type SolutionRepoRole =
  | 'backend'
  | 'frontend'
  | 'daemon'
  | 'worker'
  | 'ui-lib'
  | 'service';

export type SolutionTopology = 'steuerer-hub' | 'direct';
export type WizardFinishAction = 'none' | 'chat' | 'pipeline';
export type SessionTemplateMode = 'chat' | 'round' | 'verifier';
export type ProvisionStepStatus = 'pending' | 'running' | 'done' | 'skipped';

export interface DraftSolutionRepo {
  id: string;
  name: string;
  path: string;
  role: SolutionRepoRole;
  provider: string;
  postHook: string;
  hasClaudeDir: boolean;
  techStack: string[];
}

export interface SessionTemplate {
  id: string;
  label: string;
  mode: SessionTemplateMode;
  description: string;
  prompt: string;
}

export interface WizardStackChip {
  id: string;
  label: string;
}

export interface ProvisionStep {
  id: string;
  label: string;
  status: ProvisionStepStatus;
  detail?: string;
}

export interface RepoRoleChangeEvent {
  index: number;
  role: SolutionRepoRole;
}

export interface RepoProviderChangeEvent {
  index: number;
  provider: string;
}

export interface LayerBuildOptions {
  repos: readonly DraftSolutionRepo[];
  topology: SolutionTopology;
  selectedProvider: string;
  allowFrontendToUILib: boolean;
  triggerOnlyOnAPI: boolean;
  useWorktrees: boolean;
}

export interface InitialProvisionStepsOptions {
  autoOptimizeRepos: boolean;
  autoProvisionAIEnv: boolean;
  existingWorkspaceId: string;
  targetClientLabels: string;
  action: WizardFinishAction;
}

export const WIZARD_STEPS: readonly string[] = [
  '1. Repos wählen',
  '2. Topologie & Setup',
  '3. Starten',
];

export const WIZARD_MODE_OPTIONS: readonly ZSegmentOption[] = [
  { value: 'solution', label: 'Multi-Repo Projekt (Steuerer-Hub / Pipeline)' },
  { value: 'single', label: 'Einzelnes Repository' },
];

export const WIZARD_STACK_CHIPS: readonly WizardStackChip[] = [
  { id: 'angular', label: 'Angular' },
  { id: 'react', label: 'React' },
  { id: 'nextjs', label: 'Next.js' },
  { id: 'vue', label: 'Vue' },
  { id: 'go', label: 'Go' },
  { id: 'node', label: 'Node/TS' },
  { id: 'python', label: 'Python' },
  { id: 'rust', label: 'Rust' },
];

export const DEFAULT_SESSION_TEMPLATE_ID = 'steuerer-check';

export const DEFAULT_SESSION_PROMPT =
  'Analysiere alle beteiligten Repos über den Steuerer, prüfe die API-Verbindungen & Integration und erstelle einen klaren Befund- bzw. Umsetzungsplan.';

export const SESSION_TEMPLATES: readonly SessionTemplate[] = [
  {
    id: 'steuerer-check',
    label: 'Steuerer-Hub: Integration & Architektur prüfen',
    mode: 'chat',
    description:
      'Der Steuerer prüft alle angebundenen Repos Read-Only und verteilt gezielte Prüf- oder Fix-Aufträge parallel.',
    prompt: DEFAULT_SESSION_PROMPT,
  },
  {
    id: 'cross-repo',
    label: 'Cross-Repo API + Daemon + UI Feature',
    mode: 'chat',
    description:
      'Zerlegt ein neues Feature über Backend, Frontend, Daemon & UI-Lib mit isolierten Worktrees.',
    prompt:
      'Setze folgendes Cross-Repo-Feature sauber in Backend, Frontend, Daemon und bei Bedarf ui-lib inkl. Tests um: ',
  },
  {
    id: 'round',
    label: 'Nächste Runde (HANDOFF.md)',
    mode: 'round',
    description:
      'Bearbeitet den nächsten offenen Punkt aus HANDOFF.md sauber und aktualisiert den Handoff.',
    prompt:
      'Lies HANDOFF.md und CONTRACTS.md, bearbeite den nächsten offenen Punkt sauber und aktualisiere HANDOFF.md.',
  },
  {
    id: 'verifier',
    label: 'Verifier: Build & Tests prüfen',
    mode: 'verifier',
    description:
      'Prüft Build, Test-Suite und git diff und liefert einen klaren PASS/FAIL-Bericht.',
    prompt:
      'Prüfe Build, Test-Suite und git status/diff und liefere einen strukturierten PASS/FAIL-Bericht.',
  },
];

const CLIENT_LABELS: Readonly<Record<string, string>> = {
  agents: '.agent/',
  cursor: 'Cursor',
  antigravity: 'Antigravity',
  gemini_cli: 'Gemini CLI',
  codex: 'Codex',
};

export function resolvePreferredProvider(
  providers: readonly ProviderStatus[],
  activeProvider?: string | null,
): string {
  const preferred =
    providers.find((p) => p.id === 'antigravity' && p.found) ??
    providers.find((p) => p.found);
  return preferred?.id ?? activeProvider ?? 'antigravity';
}

export function filterScannedRepos(repos: readonly DirEntry[], query: string): DirEntry[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...repos];
  return repos.filter(
    (r) =>
      r.name.toLowerCase().includes(q) ||
      r.path.toLowerCase().includes(q) ||
      (r.suggestedRole ?? '').toLowerCase().includes(q) ||
      r.techStack.some((t) => t.toLowerCase().includes(q)),
  );
}

export function isPathSelected(
  path: string,
  wizardMode: string,
  solutionRepos: readonly DraftSolutionRepo[],
  selectedSinglePath: string,
): boolean {
  if (wizardMode === 'solution') {
    return solutionRepos.some((r) => r.path === path);
  }
  return selectedSinglePath === path;
}

export function guessRepoRole(entry: DirEntry): SolutionRepoRole {
  const suggested = (entry.suggestedRole ?? '').toLowerCase();
  if (
    suggested === 'backend' ||
    suggested === 'frontend' ||
    suggested === 'daemon' ||
    suggested === 'worker' ||
    suggested === 'ui-lib' ||
    suggested === 'service'
  ) {
    return suggested;
  }
  const n = entry.name.toLowerCase();
  const norm = n.replace(/[^a-z0-9]/g, '');
  if (
    n.includes('ui-lib') ||
    n.includes('-ui') ||
    norm.endsWith('ui') ||
    n.includes('design') ||
    n.includes('components')
  ) {
    return 'ui-lib';
  }
  if (n.includes('daemon') || n.includes('agent') || n.includes('node-agent')) {
    return 'daemon';
  }
  if (
    n.includes('worker') ||
    n.includes('queue') ||
    n.includes('job') ||
    n.includes('cron') ||
    n.includes('billing')
  ) {
    return 'worker';
  }
  if (
    n.includes('front') ||
    n.includes('web') ||
    n.includes('panel') ||
    entry.techStack.includes('Angular')
  ) {
    return 'frontend';
  }
  if (
    n.includes('back') ||
    n.includes('api') ||
    n.includes('server') ||
    entry.techStack.includes('Go') ||
    entry.techStack.includes('Rust')
  ) {
    return 'backend';
  }
  return 'service';
}

export function makeUniqueLayerId(
  name: string,
  role: string,
  existing: ReadonlySet<string>,
): string {
  if (role === 'daemon' && !existing.has('daemon') && name.toLowerCase().includes('daemon')) {
    return 'daemon';
  }
  const candidate =
    name
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, '-')
      .replace(/^-+|-+$/g, '') || role;
  if (!existing.has(candidate)) return candidate;
  let n = 2;
  while (existing.has(`${candidate}-${n}`)) n++;
  return `${candidate}-${n}`;
}

export function guessSolutionName(repoName: string): string {
  return repoName.replace(/-(backend|frontend|daemon|worker|api|web|ui)$/i, '') || repoName;
}

export function defaultHookForRole(role: SolutionRepoRole, techStack: readonly string[]): string {
  if (role === 'ui-lib') return 'npm run build:lib';
  if (role === 'frontend') return 'npm run build';
  if (techStack.includes('Go')) return 'go test ./...';
  if (techStack.includes('Rust')) return 'cargo test';
  if (techStack.includes('Python')) return 'pytest';
  if (techStack.includes('Node.js') || techStack.includes('Angular')) return 'npm test';
  return role === 'backend' || role === 'daemon' ? 'go test ./...' : '';
}

export function defaultWatchPatternsForRole(role: SolutionRepoRole): string[] {
  switch (role) {
    case 'backend':
      return [
        'api/',
        'internal/server/',
        'routes/',
        'handlers/',
        'dto/',
        'proto/',
        'openapi',
        'swagger',
        'CONTRACTS.md',
      ];
    case 'frontend':
      return ['src/app/core/', 'CONTRACTS.md'];
    case 'daemon':
      return ['proto/', 'rpc/', 'api/', 'CONTRACTS.md'];
    case 'ui-lib':
      return ['src/', 'styles/', 'public-api', 'README.md'];
    default:
      return ['CONTRACTS.md'];
  }
}

export function computeCommonParent(paths: readonly string[]): string {
  const absPaths = paths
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

export function entriesToDraftRepos(
  entries: readonly DirEntry[],
  defaultProvider: string,
): DraftSolutionRepo[] {
  const usedIds = new Set<string>();
  return entries.map((entry) => {
    const role = guessRepoRole(entry);
    const id = makeUniqueLayerId(entry.name, role, usedIds);
    usedIds.add(id);
    return {
      id,
      name: entry.name,
      path: entry.path,
      role,
      provider: defaultProvider,
      postHook: defaultHookForRole(role, entry.techStack),
      hasClaudeDir: entry.hasClaudeDir,
      techStack: [...entry.techStack],
    };
  });
}

export function buildHubSpokeRolePrompt(
  role: SolutionRepoRole,
  allowFrontendToUILib: boolean,
  uiLibIds: readonly string[],
): string {
  switch (role) {
    case 'backend':
      return 'Du bist der isolierte Backend-API-Agent. Arbeite ausschließlich im Backend-Repo, pflege CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Kommuniziere NIEMALS direkt mit anderen Repos — melde Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.';
    case 'frontend':
      return allowFrontendToUILib && uiLibIds.length > 0
        ? `Du bist der Angular/Web-Frontend-Agent. Arbeite isoliert im Frontend-Repo. Einzige erlaubte direkte Repo-Kommunikation ist ${uiLibIds.join(', ')}; für alle Backend- oder Daemon-Fragen melde dich ausschließlich beim Steuerer (TARGET_LAYER: steuerer).`
        : 'Du bist der isolierte Frontend-Agent. Melde jeden Cross-Repo-Bedarf ausschließlich per STATUS: NEEDS_UPSTREAM an TARGET_LAYER: steuerer.';
    case 'daemon':
      return 'Du bist der isolierte Service-/Daemon-Agent. Halte Protokolle & Tests stabil. Kommuniziere NIEMALS direkt mit anderen Repos — melde Rückfragen ausschließlich an TARGET_LAYER: steuerer.';
    case 'ui-lib':
      return 'Du bist der Maintainer der Shared UI-Library. Implementiere Komponenten/Props strikt Design-System-konform (nur Tokens, keine Hex-Farben oder Overrides) und baue die Library grün. Nutze bei Rückfragen TARGET_LAYER: steuerer.';
    case 'worker':
      return 'Du bist ein isolierter Background-Worker-Agent. Halte Jobs, Queues und Tests sauber. Melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: steuerer.';
    default:
      return 'Du bist ein isolierter Service-Agent. Melde Cross-Repo-Bedarf ausschließlich an TARGET_LAYER: steuerer.';
  }
}

/**
 * Wires multi-repo layers in either Steuerer-Hub (hub-and-spoke) or direct pipeline topology.
 */
export function buildSolutionLayers(options: LayerBuildOptions): LayerConfig[] {
  const {
    repos,
    topology,
    selectedProvider,
    allowFrontendToUILib,
    triggerOnlyOnAPI,
    useWorktrees,
  } = options;
  const useHub = topology === 'steuerer-hub' && repos.length >= 2;
  const isAgy = (prov: string): boolean => (prov || selectedProvider) === 'antigravity';

  const uiLibIds = repos.filter((r) => r.role === 'ui-lib').map((r) => r.id);
  const backendIds = repos.filter((r) => r.role === 'backend').map((r) => r.id);
  const downstreamIds = repos
    .filter(
      (r) =>
        r.role === 'frontend' ||
        r.role === 'daemon' ||
        r.role === 'worker' ||
        r.role === 'service',
    )
    .map((r) => r.id);

  if (useHub) {
    const hubPath = computeCommonParent(repos.map((r) => r.path)) || repos[0]?.path || '.';
    const allSpokeIds = repos.map((r) => r.id);
    const hubLayer: LayerConfig = {
      id: 'steuerer',
      name: 'Hub Orchestrator',
      role: 'orchestrator',
      agentProfile: 'architect',
      access: 'read-only',
      rolePrompt:
        'Du bist der zentrale Steuerer (Hub-Orchestrator). Du arbeitest strikt READ-ONLY, analysierst Ticket, Multi-Projekt-Graph & API-Verbindungen über alle Repos und verteilst fokussierte Teilaufträge als JSON-Plan (irrelevante Repos mit skip=true markieren). Die Repos kommunizieren NIEMALS direkt untereinander (einzige Ausnahme sofern erlaubt: frontend ↔ ui-lib) — jede andere Cross-Repo-Abstimmung vermittelst ausschließlich du.',
      path: hubPath,
      provider: selectedProvider,
      model: isAgy(selectedProvider) ? 'gemini-4-neon' : '',
      effort: isAgy(selectedProvider) ? 'high' : '',
      retryModel: isAgy(selectedProvider) ? 'gemini-4-neon-xhigh' : '',
      postHook: '',
      contractFile: '',
      watchPatterns: [],
      triggerOnlyOnContractChange: false,
      useWorktree: false,
      triggers: allSpokeIds,
      canRequest: allSpokeIds,
      requireApproval: false,
      autoBranchPrefix: '',
      maxHops: 6,
    };

    const spokeLayers: LayerConfig[] = repos.map((r) => {
      const prov = r.provider || selectedProvider;
      const agy = isAgy(prov);
      const isPlanner = r.role === 'backend' || r.role === 'ui-lib';
      const canReq =
        r.role === 'frontend' && allowFrontendToUILib && uiLibIds.length > 0
          ? [...uiLibIds, 'steuerer']
          : ['steuerer'];

      return {
        id: r.id,
        name: r.name,
        role: r.role,
        access: 'worktree-write',
        rolePrompt: buildHubSpokeRolePrompt(r.role, allowFrontendToUILib, uiLibIds),
        path: r.path,
        provider: prov,
        model: agy ? (isPlanner ? 'gemini-4-neon' : 'gemini-4-hydrogen') : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? (isPlanner ? 'gemini-4-neon-xhigh' : 'gemini-4-neon') : '',
        postHook: r.postHook || defaultHookForRole(r.role, r.techStack),
        contractFile: r.role === 'ui-lib' ? 'README.md' : 'CONTRACTS.md',
        watchPatterns: defaultWatchPatternsForRole(r.role),
        triggerOnlyOnContractChange: false,
        useWorktree: useWorktrees,
        triggers: [],
        canRequest: canReq,
        requireApproval: r.role === 'ui-lib',
        autoBranchPrefix: 'feat/agent-',
        maxHops: 6,
      };
    });

    return [hubLayer, ...spokeLayers];
  }

  return repos.map((r) => {
    const prov = r.provider || selectedProvider;
    const agy = isAgy(prov);
    if (r.role === 'backend') {
      return {
        id: r.id,
        name: r.name,
        role: 'backend',
        rolePrompt:
          'Du bist der Backend-API-Agent. Implementiere Endpunkte, DTOs und Business-Logik sauber, aktualisiere CONTRACTS.md bei API-Änderungen und halte alle Tests grün. Greife niemals auf Frontend- oder UI-Lib-Code zu.',
        path: r.path,
        provider: prov,
        model: agy ? 'gemini-4-neon' : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? 'gemini-4-neon-xhigh' : '',
        postHook: r.postHook || defaultHookForRole('backend', r.techStack),
        contractFile: 'CONTRACTS.md',
        watchPatterns: defaultWatchPatternsForRole('backend'),
        triggerOnlyOnContractChange: triggerOnlyOnAPI,
        useWorktree: useWorktrees,
        triggers: [...downstreamIds],
        canRequest: [],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    }
    if (r.role === 'frontend') {
      return {
        id: r.id,
        name: r.name,
        role: 'frontend',
        rolePrompt:
          'Du bist der Frontend-Agent. Binde geänderte Backend-APIs typsicher an und nutze konsequent Design-System-Komponenten & CSS-Tokens. Fehlt eine UI-Komponente/Variante, melde STATUS: NEEDS_UPSTREAM an die UI-Lib.',
        path: r.path,
        provider: prov,
        model: agy ? 'gemini-4-hydrogen' : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? 'gemini-4-neon' : '',
        postHook: r.postHook || 'npm run build',
        contractFile: 'CONTRACTS.md',
        watchPatterns: defaultWatchPatternsForRole('frontend'),
        useWorktree: useWorktrees,
        triggers: [],
        canRequest: [...uiLibIds, ...backendIds],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    }
    if (r.role === 'daemon') {
      return {
        id: r.id,
        name: r.name,
        role: 'daemon',
        rolePrompt:
          'Du bist der Node-Daemon-Agent. Synchronisiere Protokoll-, Event- und API-Änderungen aus dem Backend sauber, achte auf Ausfallsicherheit und Tests. Keine UI-Abhängigkeiten.',
        path: r.path,
        provider: prov,
        model: agy ? 'gemini-4-hydrogen' : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? 'gemini-4-neon' : '',
        postHook: r.postHook || defaultHookForRole('daemon', r.techStack),
        contractFile: 'CONTRACTS.md',
        watchPatterns: defaultWatchPatternsForRole('daemon'),
        useWorktree: useWorktrees,
        triggers: [],
        canRequest: [...backendIds],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    }
    if (r.role === 'worker') {
      return {
        id: r.id,
        name: r.name,
        role: 'worker',
        rolePrompt:
          'Du bist ein spezialisierter Background-Worker-Agent. Halte Jobs, Queues und Payload-Schemas synchron mit den Backend-Contracts und sichere Idempotenz sowie Fehlerbehandlung mit Tests ab.',
        path: r.path,
        provider: prov,
        model: agy ? 'gemini-4-hydrogen' : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? 'gemini-4-neon' : '',
        postHook: r.postHook || defaultHookForRole('worker', r.techStack),
        contractFile: 'CONTRACTS.md',
        useWorktree: useWorktrees,
        triggers: [],
        canRequest: [...backendIds],
        requireApproval: false,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    }
    if (r.role === 'ui-lib') {
      return {
        id: r.id,
        name: r.name,
        role: 'ui-lib',
        rolePrompt:
          'Du bist der Maintainer der Shared UI-Library. Setze angeforderte Komponenten/Props strikt Design-System-konform (nur Tokens, keine Breaking Changes) auf dem Feature-Branch um und baue die Library grün.',
        path: r.path,
        provider: prov,
        model: agy ? 'gemini-4-neon' : '',
        effort: agy ? 'high' : '',
        retryModel: agy ? 'gemini-4-neon-xhigh' : '',
        postHook: r.postHook || 'npm run build:lib',
        contractFile: 'README.md',
        watchPatterns: defaultWatchPatternsForRole('ui-lib'),
        useWorktree: useWorktrees,
        triggers: [],
        canRequest: [],
        requireApproval: true,
        autoBranchPrefix: 'feat/agent-',
        maxHops: 2,
      };
    }
    return {
      id: r.id,
      name: r.name,
      role: 'service',
      rolePrompt:
        'Du bist der Service-Agent für dieses Repository. Halte Schnittstellen konsistent zum Backend-Contract.',
      path: r.path,
      provider: prov,
      postHook: r.postHook || '',
      contractFile: 'CONTRACTS.md',
      useWorktree: useWorktrees,
      triggers: [],
      canRequest: [...backendIds],
      requireApproval: false,
      autoBranchPrefix: 'feat/agent-',
      maxHops: 2,
    };
  });
}

export function computeAutoTargetClients(providers: readonly ProviderStatus[]): string[] {
  const clients = ['agents', 'cursor'];
  for (const p of providers) {
    if (!p.found) continue;
    if (p.id === 'antigravity' && !clients.includes('antigravity')) clients.push('antigravity');
    if (p.id === 'gemini-cli' && !clients.includes('gemini_cli')) clients.push('gemini_cli');
    if (p.id === 'codex' && !clients.includes('codex')) clients.push('codex');
  }
  return clients;
}

export function formatAutoTargetClientLabels(providers: readonly ProviderStatus[]): string {
  return computeAutoTargetClients(providers)
    .map((id) => CLIENT_LABELS[id] ?? id)
    .join(', ');
}

export function buildInitialProvisionSteps(
  options: InitialProvisionStepsOptions,
): ProvisionStep[] {
  const steps: ProvisionStep[] = [
    {
      id: 'workspace',
      label: 'Workspace, Topologie & .agent/ Harness anlegen',
      status: 'running',
    },
    {
      id: 'graph',
      label: 'Code Knowledge Graph & AI-Readiness aufbauen',
      status: options.autoOptimizeRepos && !options.existingWorkspaceId ? 'pending' : 'skipped',
    },
    {
      id: 'mcp',
      label: `MCP-Server & Stack-Regeln einrichten (${options.targetClientLabels})`,
      status: options.autoProvisionAIEnv && !options.existingWorkspaceId ? 'pending' : 'skipped',
    },
  ];
  if (options.action !== 'none') {
    steps.push({
      id: 'launch',
      label:
        options.action === 'pipeline'
          ? 'Multi-Repo Pipeline starten'
          : 'Erste Agent-Session starten',
      status: 'pending',
    });
  }
  return steps;
}

export function updateProvisionStepState(
  steps: readonly ProvisionStep[],
  id: string,
  status: ProvisionStepStatus,
  detail?: string,
): ProvisionStep[] {
  return steps.map((s) => (s.id === id ? { ...s, status, detail: detail ?? s.detail } : s));
}

export function provisionStatusBadge(status: ProvisionStepStatus): ZBadgeStatus {
  if (status === 'done') return 'success';
  if (status === 'running') return 'info';
  return 'neutral';
}

export function provisionStatusLabel(status: ProvisionStepStatus): string {
  if (status === 'done') return 'Fertig';
  if (status === 'running') return 'Aktiv';
  if (status === 'skipped') return 'Übersprungen';
  return 'Wartet';
}

export function resolveStartLayerId(layers: readonly LayerConfig[]): string {
  return (
    layers.find((l) => l.role === 'orchestrator')?.id ??
    layers.find((l) => l.role === 'backend')?.id ??
    layers[0]?.id ??
    ''
  );
}

export function extractWizardErrorMessage(err: unknown): string {
  return (err as { error?: { error?: string } })?.error?.error ?? 'Einrichtung fehlgeschlagen.';
}
