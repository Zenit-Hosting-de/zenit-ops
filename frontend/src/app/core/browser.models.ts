// --- Built-in CDP Browser Automation, MCP Browser Tools & QA Test-Agent ---

export interface BrowserConsoleEntry {
  level: string;
  text: string;
  url?: string;
  line?: number;
  timestamp: string;
}

export interface BrowserNetworkError {
  url: string;
  method?: string;
  status?: number;
  errorText?: string;
  resourceType?: string;
  timestamp: string;
}

export interface BrowserInteractiveElement {
  tag: string;
  role?: string;
  text?: string;
  selector: string;
  type?: string;
  name?: string;
  href?: string;
  placeholder?: string;
  ariaLabel?: string;
}

export interface BrowserDOMSnapshot {
  url: string;
  title: string;
  headings: string[];
  elements: BrowserInteractiveElement[];
  textPreview: string;
  elementCount: number;
}

export interface BrowserStatusInfo {
  available: boolean;
  binaryPath?: string;
  running: boolean;
  currentUrl?: string;
  title?: string;
  viewportWidth: number;
  viewportHeight: number;
  consoleCount: number;
  consoleErrors: number;
  networkErrors: number;
  lastScreenshot?: string;
}

export interface BrowserNavigateResult {
  url: string;
  title: string;
  status: number;
  consoleErrors: number;
  networkErrors: number;
  durationMs: number;
  screenshot?: string;
}

export interface BrowserTestStep {
  action:
    | 'navigate'
    | 'wait'
    | 'click'
    | 'type'
    | 'assert_text'
    | 'assert_selector'
    | 'assert_no_console_errors'
    | 'assert_no_network_errors'
    | 'screenshot'
    | 'eval'
    | 'viewport';
  target?: string;
  value?: string;
  timeoutMs?: number;
}

export interface BrowserTestScenario {
  id: string;
  name: string;
  description?: string;
  baseUrl: string;
  viewportWidth?: number;
  viewportHeight?: number;
  steps: BrowserTestStep[];
}

export interface BrowserStepResult {
  index: number;
  action: string;
  target?: string;
  value?: string;
  passed: boolean;
  message: string;
  durationMs: number;
  screenshotDataUrl?: string;
}

export interface BrowserTestRunResult {
  id: string;
  workspaceId: string;
  scenarioName: string;
  baseUrl: string;
  passed: boolean;
  totalSteps: number;
  passedSteps: number;
  failedSteps: number;
  durationSec: number;
  steps: BrowserStepResult[];
  consoleErrors: BrowserConsoleEntry[];
  networkErrors: BrowserNetworkError[];
  finalScreenshot?: string;
  createdAt: string;
}

// --- Browser A11y/Perf Audit ---

export interface BrowserAuditFinding {
  id: string;
  category: 'a11y' | 'performance' | 'seo' | 'hygiene' | string;
  severity: 'critical' | 'warning' | 'info' | string;
  title: string;
  detail: string;
  selector?: string;
  count?: number;
}

export interface BrowserAuditMetrics {
  ttfbMs: number;
  domContentLoadedMs: number;
  loadTimeMs: number;
  domNodeCount: number;
  resourceCount: number;
  imageCount: number;
  missingAltImages: number;
  unlabeledControls: number;
  duplicateIdCount: number;
  headingCount: number;
  h1Count: number;
  consoleErrors: number;
  networkErrors: number;
}

export interface BrowserPageAuditReport {
  url: string;
  title: string;
  lang: string;
  hasViewport: boolean;
  auditedAt: string;
  durationMs: number;
  overallScore: number;
  a11yScore: number;
  perfScore: number;
  hygieneScore: number;
  grade: string;
  metrics: BrowserAuditMetrics;
  findings: BrowserAuditFinding[];
  summary: string;
}
