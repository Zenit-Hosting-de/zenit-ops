import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
  SelfDevBrowserSummary,
  SelfDevRun,
  SelfDevRunStatus,
  SelfDevStep,
} from '../../core/selfdev.models';
import { SelfDevRunPanelComponent } from './self-dev-run-panel.component';
import type { CopyRequestEvent } from './self-dev-run-panel.component';

interface RunPanelInputs {
  run: SelfDevRun;
  prodPort: number;
  activeRunId: string | null;
  loadingRunDetail: boolean;
  cancelingRun: boolean;
  startingPromote: boolean;
  isAnyRunActive: boolean;
  liveAgentStreamByRun: Record<string, string>;
}

function makeStep(overrides: Partial<SelfDevStep> = {}): SelfDevStep {
  return {
    id: 'step-1',
    name: 'CSS Audit',
    phase: 'verify',
    status: 'passed',
    durationSec: 0.4,
    ...overrides,
  };
}

function makeRun(overrides: Partial<SelfDevRun> = {}): SelfDevRun {
  return {
    id: 'run-1234567890abcdef',
    workspaceId: 'ws-1',
    kind: 'verify',
    status: 'PASSED',
    steps: [],
    startedAt: '2026-12-27T10:00:00Z',
    ...overrides,
  };
}

function makeBrowserSummary(
  overrides: Partial<SelfDevBrowserSummary> = {},
): SelfDevBrowserSummary {
  return {
    route: '/self-dev',
    url: 'http://127.0.0.1:4200/self-dev',
    passed: true,
    score: 96,
    grade: 'A',
    consoleErrors: 0,
    networkErrors: 0,
    ...overrides,
  };
}

function normalizedText(el: Element | null | undefined): string {
  return (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
}

describe('SelfDevRunPanelComponent', () => {
  let fixture: ComponentFixture<SelfDevRunPanelComponent> | undefined;
  let component: SelfDevRunPanelComponent;

  const getRoot = (): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    return fixture.nativeElement as HTMLElement;
  };

  const renderPanel = (overrides: Partial<RunPanelInputs> = {}): HTMLElement => {
    if (!fixture) {
      throw new Error('Fixture not created');
    }
    const defaults: RunPanelInputs = {
      run: makeRun(),
      prodPort: 3333,
      activeRunId: null,
      loadingRunDetail: false,
      cancelingRun: false,
      startingPromote: false,
      isAnyRunActive: false,
      liveAgentStreamByRun: {},
    };
    const merged: RunPanelInputs = {
      ...defaults,
      ...overrides,
    };

    fixture.componentRef.setInput('run', merged.run);
    fixture.componentRef.setInput('prodPort', merged.prodPort);
    fixture.componentRef.setInput('activeRunId', merged.activeRunId);
    fixture.componentRef.setInput('loadingRunDetail', merged.loadingRunDetail);
    fixture.componentRef.setInput('cancelingRun', merged.cancelingRun);
    fixture.componentRef.setInput('startingPromote', merged.startingPromote);
    fixture.componentRef.setInput('isAnyRunActive', merged.isAnyRunActive);
    fixture.componentRef.setInput('liveAgentStreamByRun', merged.liveAgentStreamByRun);
    fixture.detectChanges();
    return getRoot();
  };

  const findButtonByText = (label: string): HTMLButtonElement | undefined =>
    Array.from(getRoot().querySelectorAll<HTMLButtonElement>('button')).find((btn) =>
      normalizedText(btn).includes(label),
    );

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SelfDevRunPanelComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(SelfDevRunPanelComponent);
    component = fixture.componentInstance;
  });

  afterEach(() => {
    fixture?.destroy();
    fixture = undefined;
    vi.restoreAllMocks();
  });

  describe('empty and selected run states', () => {
    it('renders empty step state, metadata strip, and hides optional sections for a minimal run', () => {
      const root = renderPanel({
        run: makeRun({
          id: 'run-1234567890abcdef',
          kind: 'verify',
          status: 'PASSED',
          steps: [],
        }),
      });

      const panel = root.querySelector('z-panel');
      expect(panel?.getAttribute('aria-busy')).toBeNull();
      expect(normalizedText(root.querySelector('.z-panel__title'))).toBe(
        'Lauf-Details: Verifikation',
      );
      expect(normalizedText(root.querySelector('.sd-run-meta'))).toContain('ID: run-1234567890');
      expect(normalizedText(root.querySelector('.sd-run-meta'))).toContain('0/0 Schritte');
      expect(normalizedText(root.querySelector('.sd-step-empty'))).toBe(
        'Keine Einzelschritte protokolliert.',
      );
      expect(root.querySelector('.sd-step-empty z-spinner')).toBeNull();
      expect(root.querySelector('ol.sd-stepper')).toBeNull();
      expect(root.querySelector('.sd-task-quote')).toBeNull();
      expect(root.querySelector('z-alert')).toBeNull();
      expect(root.querySelector('.sd-promote-callout')).toBeNull();
      expect(root.querySelector('section[aria-label="KI-Agent Live-Ausgabe"]')).toBeNull();
      expect(root.querySelector('section[aria-label="Browser-Audit Ergebnisse"]')).toBeNull();
      expect(root.querySelector('section[aria-label="Promote- und Backup-Details"]')).toBeNull();
      expect(root.querySelector('z-disclosure')).toBeNull();
    });

    it('renders initializing spinner and start timestamp when a RUNNING run has no steps or duration', () => {
      const root = renderPanel({
        run: makeRun({
          kind: 'auto-loop',
          status: 'RUNNING',
          provider: 'claude',
          model: 'sonnet',
          steps: [],
          durationSec: undefined,
          startedAt: '2026-12-27T10:15:30Z',
        }),
      });

      expect(normalizedText(root.querySelector('.z-panel__title'))).toBe(
        'Live-Lauf: Autonomer Loop',
      );
      const meta = normalizedText(root.querySelector('.sd-run-meta'));
      expect(meta).toContain('claude / sonnet');
      expect(meta).toContain('Gestartet');
      expect(root.querySelector('.sd-step-empty z-spinner')).not.toBeNull();
      expect(normalizedText(root.querySelector('.sd-step-empty'))).toContain(
        'Lauf wird initialisiert…',
      );
    });

    it('marks z-panel aria-busy while loadingRunDetail is true', () => {
      const root = renderPanel({ loadingRunDetail: true });
      expect(root.querySelector('z-panel')?.getAttribute('aria-busy')).toBe('true');

      renderPanel({ loadingRunDetail: false });
      expect(root.querySelector('z-panel')?.getAttribute('aria-busy')).toBeNull();
    });

    it('renders focus button only when viewing a run different from activeRunId and emits focusActiveRun', () => {
      const onFocus = vi.fn<() => void>();
      component.focusActiveRun.subscribe(onFocus);

      renderPanel({
        run: makeRun({ id: 'run-live' }),
        activeRunId: 'run-live',
      });
      expect(findButtonByText('Zum Live-Lauf')).toBeUndefined();

      renderPanel({
        run: makeRun({ id: 'run-selected-old' }),
        activeRunId: null,
      });
      expect(findButtonByText('Zum Live-Lauf')).toBeUndefined();

      renderPanel({
        run: makeRun({ id: 'run-selected-old' }),
        activeRunId: 'run-live',
      });
      const focusBtn = findButtonByText('Zum Live-Lauf');
      expect(focusBtn).toBeDefined();
      focusBtn?.click();
      expect(onFocus).toHaveBeenCalledTimes(1);
    });

    it('renders task quote, iteration badge, provider without model slash, and runner log tail', () => {
      const root = renderPanel({
        run: makeRun({
          provider: 'gemini',
          model: undefined,
          iteration: 2,
          maxIterations: 3,
          durationSec: 12,
          task: 'Add unit tests for run panel',
          logTail: ['line one', 'line two'],
        }),
      });

      const meta = normalizedText(root.querySelector('.sd-run-meta'));
      expect(meta).toContain('gemini');
      expect(meta).not.toContain('gemini /');
      expect(meta).toContain('12 s');

      const headerBadges = Array.from(root.querySelectorAll('.z-panel__header z-badge'));
      expect(headerBadges).toHaveLength(2);
      expect(headerBadges[1].classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(headerBadges[1])).toBe('Runde 2/3');

      expect(normalizedText(root.querySelector('.sd-task-quote'))).toContain('Auftrag');
      expect(normalizedText(root.querySelector('.sd-task-quote'))).toContain(
        'Add unit tests for run panel',
      );

      const disclosure = root.querySelector('details.z-disclosure');
      expect(disclosure).not.toBeNull();
      expect(normalizedText(disclosure?.querySelector('summary'))).toContain(
        'Runner-Protokoll (letzte Zeilen)',
      );
      expect(normalizedText(disclosure?.querySelector('summary small'))).toBe('2 Zeilen');
      expect(root.querySelector('.sd-log-pre')?.textContent?.trim()).toBe('line one\nline two');
    });
  });

  describe('status badges and promoted artifact states', () => {
    interface StatusCase {
      status: SelfDevRunStatus;
      kind: SelfDevRun['kind'];
      expectedTitle: string;
      expectedLabel: string;
      expectedModifier: string;
    }

    const statusCases: readonly StatusCase[] = [
      {
        status: 'RUNNING',
        kind: 'auto-loop',
        expectedTitle: 'Live-Lauf: Autonomer Loop',
        expectedLabel: 'Läuft',
        expectedModifier: 'z-badge--info',
      },
      {
        status: 'FAILED',
        kind: 'verify',
        expectedTitle: 'Lauf-Details: Verifikation',
        expectedLabel: 'Fehlgeschlagen',
        expectedModifier: 'z-badge--danger',
      },
      {
        status: 'CANCELED',
        kind: 'auto-loop',
        expectedTitle: 'Lauf-Details: Autonomer Loop',
        expectedLabel: 'Abgebrochen',
        expectedModifier: 'z-badge--warning',
      },
      {
        status: 'PASSED',
        kind: 'verify',
        expectedTitle: 'Lauf-Details: Verifikation',
        expectedLabel: 'Bestanden',
        expectedModifier: 'z-badge--success',
      },
      {
        status: 'READY_TO_PROMOTE',
        kind: 'auto-loop',
        expectedTitle: 'Lauf-Details: Autonomer Loop',
        expectedLabel: 'Bereit für Promote',
        expectedModifier: 'z-badge--success',
      },
    ];

    it.each(statusCases)(
      'renders $status header badge with dot and expected panel title',
      ({ status, kind, expectedTitle, expectedLabel, expectedModifier }) => {
        const root = renderPanel({
          run: makeRun({ kind, status }),
        });

        expect(normalizedText(root.querySelector('.z-panel__title'))).toBe(expectedTitle);
        const badge = root.querySelector('.z-panel__header z-badge');
        expect(badge).not.toBeNull();
        expect(badge?.classList.contains('z-badge')).toBe(true);
        expect(badge?.classList.contains(expectedModifier)).toBe(true);
        expect(badge?.querySelector('.z-badge__dot')).not.toBeNull();
        expect(normalizedText(badge)).toBe(expectedLabel);
      },
    );

    it('renders promoted run status badge and healthy artifact details', () => {
      const root = renderPanel({
        run: makeRun({
          kind: 'promote',
          status: 'PASSED',
          healthOk: true,
          restartScheduled: true,
          promotedBinary: '/usr/local/bin/zenit-ops',
          backupBinary: '/usr/local/bin/zenit-ops.prev',
        }),
      });

      expect(normalizedText(root.querySelector('.z-panel__title'))).toBe(
        'Lauf-Details: Self-Promote',
      );
      const headerBadge = root.querySelector('.z-panel__header z-badge');
      expect(headerBadge?.classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(headerBadge)).toBe('Bestanden');

      const section = root.querySelector('section[aria-label="Promote- und Backup-Details"]');
      expect(section).not.toBeNull();
      const badges = Array.from(section?.querySelectorAll('z-badge') ?? []);
      expect(badges).toHaveLength(2);
      expect(badges[0].classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(badges[0])).toBe('Healthcheck bestanden');
      expect(badges[1].classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(badges[1])).toBe('Daemon-Neustart ausgelöst');
      expect(normalizedText(section)).toContain('Installiert: /usr/local/bin/zenit-ops');
      expect(normalizedText(section)).toContain('Backup: /usr/local/bin/zenit-ops.prev');
    });

    it('renders failed healthcheck and rollback warning badges when promotion rolls back', () => {
      const root = renderPanel({
        run: makeRun({
          kind: 'promote',
          status: 'FAILED',
          healthOk: false,
          rolledBack: true,
          backupBinary: '/usr/local/bin/zenit-ops.prev',
        }),
      });

      const section = root.querySelector('section[aria-label="Promote- und Backup-Details"]');
      const badges = Array.from(section?.querySelectorAll('z-badge') ?? []);
      expect(badges).toHaveLength(2);
      expect(badges[0].classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(badges[0])).toBe('Healthcheck fehlgeschlagen');
      expect(badges[1].classList.contains('z-badge--warning')).toBe(true);
      expect(normalizedText(badges[1])).toBe('Rollback durchgeführt');
    });
  });

  describe('error alert rendering', () => {
    it('renders danger z-alert with role="alert" and suppresses summary when run.error is set', () => {
      const root = renderPanel({
        run: makeRun({
          status: 'FAILED',
          error: 'go test -race reported a data race',
          summary: 'Should not appear while error is set',
        }),
      });

      const alert = root.querySelector('z-alert');
      expect(alert).not.toBeNull();
      expect(alert?.classList.contains('z-alert--danger')).toBe(true);
      expect(alert?.getAttribute('role')).toBe('alert');
      expect(normalizedText(alert?.querySelector('z-icon'))).toBe('error');
      expect(normalizedText(alert?.querySelector('.z-alert__title'))).toBe(
        'Lauf mit Fehler beendet',
      );
      expect(normalizedText(alert?.querySelector('.z-alert__body'))).toBe(
        'go test -race reported a data race',
      );
      expect(root.textContent ?? '').not.toContain('Should not appear while error is set');
    });

    it('renders summary paragraph and omits z-alert when run.error is absent', () => {
      const root = renderPanel({
        run: makeRun({
          status: 'PASSED',
          summary: 'Alle 6 Gates bestanden',
        }),
      });

      expect(root.querySelector('z-alert')).toBeNull();
      expect(root.textContent ?? '').toContain('Alle 6 Gates bestanden');
    });
  });

  describe('step list and live agent output', () => {
    it('renders step modifiers, icons, badges, commands, durations, and output disclosure states', () => {
      const steps: SelfDevStep[] = [
        makeStep({
          id: 's-pass',
          name: 'CSS Token Audit',
          phase: 'verify',
          status: 'passed',
          command: 'make css-audit',
          durationSec: 0.4,
          output: 'ok',
        }),
        makeStep({
          id: 's-fail',
          name: 'Go Vet',
          phase: 'verify',
          status: 'failed',
          iteration: 2,
          exitCode: 1,
          durationSec: 3.2,
          output: 'vet line 1\nvet line 2',
        }),
        makeStep({
          id: 's-run',
          name: 'Implement Patch',
          phase: 'agent',
          status: 'running',
        }),
        makeStep({
          id: 's-skip',
          name: 'Browser Audit',
          phase: 'browser',
          status: 'skipped',
        }),
        makeStep({
          id: 's-pend',
          name: 'Self Promote',
          phase: 'promote',
          status: 'pending',
          exitCode: 0,
        }),
      ];

      const root = renderPanel({
        run: makeRun({
          status: 'RUNNING',
          steps,
        }),
      });

      expect(normalizedText(root.querySelector('.sd-run-meta'))).toContain('1/5 Schritte');
      const items = Array.from(root.querySelectorAll('ol.sd-stepper > li.sd-step'));
      expect(items).toHaveLength(5);

      // Passed step
      expect(items[0].classList.contains('sd-step--passed')).toBe(true);
      const passedIcon = items[0].querySelector('.sd-step__icon z-icon');
      expect(normalizedText(passedIcon)).toBe('check_circle');
      expect(passedIcon?.classList.contains('sd-icon--success')).toBe(true);
      expect(normalizedText(items[0].querySelector('.sd-step__cmd'))).toBe('make css-audit');
      expect(normalizedText(items[0])).toContain('0,4 s');
      const passedDetails = items[0].querySelector<HTMLDetailsElement>('details.z-disclosure');
      expect(passedDetails?.open).toBe(false);
      expect(normalizedText(passedDetails?.querySelector('summary small'))).toBe('1 Zeile');

      // Failed step
      expect(items[1].classList.contains('sd-step--failed')).toBe(true);
      const failedIcon = items[1].querySelector('.sd-step__icon z-icon');
      expect(normalizedText(failedIcon)).toBe('cancel');
      expect(failedIcon?.classList.contains('sd-icon--danger')).toBe(true);
      const failBadges = Array.from(items[1].querySelectorAll('.sd-step__top z-badge'));
      expect(failBadges.map((b) => normalizedText(b))).toEqual(['Verify', 'Runde 2', 'Exit 1']);
      expect(failBadges[2].classList.contains('z-badge--danger')).toBe(true);
      const failedDetails = items[1].querySelector<HTMLDetailsElement>('details.z-disclosure');
      expect(failedDetails?.open).toBe(true);
      expect(normalizedText(failedDetails?.querySelector('summary small'))).toBe('2 Zeilen');

      // Running step
      expect(items[2].classList.contains('sd-step--running')).toBe(true);
      expect(items[2].querySelector('.sd-step__icon z-spinner')).not.toBeNull();
      const runBadge = items[2].querySelector('.sd-step__top z-badge');
      expect(runBadge?.classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(runBadge)).toBe('Agent');

      // Skipped step
      expect(items[3].classList.contains('sd-step--skipped')).toBe(true);
      const skippedIcon = items[3].querySelector('.sd-step__icon z-icon');
      expect(normalizedText(skippedIcon)).toBe('skip_next');
      expect(skippedIcon?.classList.contains('sd-icon--muted')).toBe(true);
      expect(normalizedText(items[3].querySelector('.sd-step__top z-badge'))).toBe('Browser');

      // Pending step (exit badge suppressed when status !== failed)
      expect(items[4].classList.contains('sd-step--passed')).toBe(false);
      expect(items[4].classList.contains('sd-step--failed')).toBe(false);
      expect(items[4].classList.contains('sd-step--running')).toBe(false);
      expect(items[4].classList.contains('sd-step--skipped')).toBe(false);
      const pendingIcon = items[4].querySelector('.sd-step__icon z-icon');
      expect(normalizedText(pendingIcon)).toBe('schedule');
      expect(pendingIcon?.classList.contains('sd-icon--muted')).toBe(true);
      const pendingBadges = Array.from(items[4].querySelectorAll('.sd-step__top z-badge'));
      expect(pendingBadges).toHaveLength(1);
      expect(pendingBadges[0].classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(pendingBadges[0])).toBe('Promote');
    });

    it('emits copyRequested with step output when clicking step copy button', () => {
      const onCopy = vi.fn<(event: CopyRequestEvent) => void>();
      component.copyRequested.subscribe(onCopy);

      renderPanel({
        run: makeRun({
          steps: [makeStep({ id: 's-out', status: 'failed', output: 'failure trace' })],
        }),
      });

      const copyBtn = findButtonByText('Kopieren');
      expect(copyBtn).toBeDefined();
      copyBtn?.click();

      expect(onCopy).toHaveBeenCalledTimes(1);
      expect(onCopy).toHaveBeenCalledWith({
        text: 'failure trace',
        successMessage: 'Schritt-Ausgabe kopiert',
      });
    });

    it('prefers longer live agent stream, shows Streaming badge, and emits copyRequested', () => {
      const onCopy = vi.fn<(event: CopyRequestEvent) => void>();
      component.copyRequested.subscribe(onCopy);

      const root = renderPanel({
        run: makeRun({
          id: 'run-agent-1',
          kind: 'auto-loop',
          status: 'RUNNING',
          agentOutput: 'short',
          steps: [makeStep({ id: 'a1', phase: 'agent', status: 'running' })],
        }),
        liveAgentStreamByRun: {
          'run-agent-1': 'Longer live streamed patch output',
        },
      });

      const section = root.querySelector('section[aria-label="KI-Agent Live-Ausgabe"]');
      expect(section).not.toBeNull();
      const streamBadge = section?.querySelector('z-badge');
      expect(streamBadge?.classList.contains('z-badge--info')).toBe(true);
      expect(normalizedText(streamBadge)).toBe('Streaming');
      expect(section?.querySelector('.sd-agent-stream')?.textContent?.trim()).toBe(
        'Longer live streamed patch output',
      );

      const copyBtn = section?.querySelector<HTMLButtonElement>('button');
      expect(copyBtn).not.toBeNull();
      copyBtn?.click();
      expect(onCopy).toHaveBeenCalledWith({
        text: 'Longer live streamed patch output',
        successMessage: 'Agent-Ausgabe kopiert',
      });
    });

    it('renders waiting placeholder without copy button when agent step runs with empty output', () => {
      const root = renderPanel({
        run: makeRun({
          id: 'run-agent-empty',
          kind: 'auto-loop',
          status: 'RUNNING',
          agentOutput: '',
          steps: [makeStep({ id: 'a1', phase: 'agent', status: 'running' })],
        }),
        liveAgentStreamByRun: {},
      });

      const section = root.querySelector('section[aria-label="KI-Agent Live-Ausgabe"]');
      expect(section).not.toBeNull();
      expect(section?.querySelector('.sd-agent-stream')?.textContent?.trim()).toBe(
        'Warte auf Ausgabe des KI-Agenten…',
      );
      expect(section?.querySelector('button')).toBeNull();
    });
  });

  describe('browser audit results', () => {
    it('renders pass/fail browser cards with target="_blank" and rel="noopener noreferrer" links', () => {
      const results: SelfDevBrowserSummary[] = [
        makeBrowserSummary({
          route: '/',
          url: 'http://127.0.0.1:4200/',
          passed: true,
          score: 96,
          grade: 'A',
          consoleErrors: 0,
          networkErrors: 0,
          summary: 'Clean cockpit render',
        }),
        makeBrowserSummary({
          route: '/self-dev',
          url: 'http://127.0.0.1:4200/self-dev',
          passed: false,
          score: 64,
          grade: 'C',
          consoleErrors: 2,
          networkErrors: 1,
          summary: 'Console warning detected',
        }),
      ];

      const root = renderPanel({
        run: makeRun({
          browserResults: results,
        }),
      });

      const section = root.querySelector('section[aria-label="Browser-Audit Ergebnisse"]');
      expect(section).not.toBeNull();
      expect(normalizedText(section?.querySelector('.sd-section__head'))).toContain(
        'Ø 80/100 (1/2 grün)',
      );

      const cards = Array.from(section?.querySelectorAll('.sd-browser-card') ?? []);
      expect(cards).toHaveLength(2);

      expect(cards[0].classList.contains('sd-browser-card--pass')).toBe(true);
      const passBadges = Array.from(cards[0].querySelectorAll('z-badge'));
      expect(passBadges[0].classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(passBadges[0])).toBe('Grün');
      expect(passBadges[1].classList.contains('z-badge--success')).toBe(true);
      expect(normalizedText(passBadges[1])).toBe('Note A');
      expect(normalizedText(cards[0].querySelector('.sd-score-value'))).toBe('96/100');
      expect(cards[0].querySelectorAll('.sd-err-ok')).toHaveLength(2);
      expect(cards[0].textContent ?? '').toContain('Clean cockpit render');

      expect(cards[1].classList.contains('sd-browser-card--fail')).toBe(true);
      const failBadges = Array.from(cards[1].querySelectorAll('z-badge'));
      expect(failBadges[0].classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(failBadges[0])).toBe('Fehler');
      expect(failBadges[1].classList.contains('z-badge--danger')).toBe(true);
      expect(normalizedText(failBadges[1])).toBe('Note C');
      expect(normalizedText(cards[1].querySelector('.sd-score-value'))).toBe('64/100');
      expect(cards[1].querySelectorAll('.sd-err-bad')).toHaveLength(2);
      expect(normalizedText(cards[1].querySelector('.sd-browser-card__errors'))).toContain(
        '2 Konsole',
      );
      expect(normalizedText(cards[1].querySelector('.sd-browser-card__errors'))).toContain(
        '1 Netzwerk',
      );

      const links = Array.from(section?.querySelectorAll<HTMLAnchorElement>('a.sd-ext-link') ?? []);
      expect(links).toHaveLength(2);
      expect(links[0].getAttribute('href')).toBe('http://127.0.0.1:4200/');
      expect(links[0].getAttribute('target')).toBe('_blank');
      expect(links[0].getAttribute('rel')).toBe('noopener noreferrer');
      expect(links[1].getAttribute('href')).toBe('http://127.0.0.1:4200/self-dev');
      expect(links[1].getAttribute('target')).toBe('_blank');
      expect(links[1].getAttribute('rel')).toBe('noopener noreferrer');
    });

    it('omits anchor element when browser audit entry has no url', () => {
      const root = renderPanel({
        run: makeRun({
          browserResults: [makeBrowserSummary({ route: '/offline', url: '' })],
        }),
      });

      const card = root.querySelector('.sd-browser-card');
      expect(card).not.toBeNull();
      expect(normalizedText(card)).toContain('/offline');
      expect(card?.querySelector('a.sd-ext-link')).toBeNull();
    });
  });

  describe('promote and cancel action outputs', () => {
    it('emits cancelRun with current run id while RUNNING and hides cancel button for terminal runs', () => {
      const onCancel = vi.fn<(runId: string) => void>();
      component.cancelRun.subscribe(onCancel);

      renderPanel({
        run: makeRun({ id: 'run-active-42', status: 'RUNNING' }),
      });

      const cancelBtn = findButtonByText('Abbrechen');
      expect(cancelBtn).toBeDefined();
      expect(cancelBtn?.classList.contains('z-btn--danger')).toBe(true);
      expect(cancelBtn?.disabled).toBe(false);
      cancelBtn?.click();

      expect(onCancel).toHaveBeenCalledTimes(1);
      expect(onCancel).toHaveBeenCalledWith('run-active-42');

      renderPanel({
        run: makeRun({ id: 'run-active-42', status: 'PASSED' }),
      });
      expect(findButtonByText('Abbrechen')).toBeUndefined();
    });

    it('disables cancel button, sets aria-busy, and suppresses click while cancelingRun is true', () => {
      const onCancel = vi.fn<(runId: string) => void>();
      component.cancelRun.subscribe(onCancel);

      renderPanel({
        run: makeRun({ id: 'run-active-42', status: 'RUNNING' }),
        cancelingRun: true,
      });

      const cancelBtn = findButtonByText('Abbrechen');
      expect(cancelBtn).toBeDefined();
      expect(cancelBtn?.disabled).toBe(true);
      expect(cancelBtn?.getAttribute('aria-busy')).toBe('true');
      expect(cancelBtn?.querySelector('z-spinner')).not.toBeNull();

      cancelBtn?.click();
      expect(onCancel).not.toHaveBeenCalled();
    });

    it('renders READY_TO_PROMOTE callout with prodPort and emits promoteReadyRun', () => {
      const onPromote = vi.fn<() => void>();
      component.promoteReadyRun.subscribe(onPromote);

      const root = renderPanel({
        run: makeRun({ kind: 'auto-loop', status: 'READY_TO_PROMOTE' }),
        prodPort: 3444,
      });

      expect(root.querySelector('.sd-promote-callout')).not.toBeNull();
      const promoteBtn = findButtonByText('Jetzt auf :3444 promoten');
      expect(promoteBtn).toBeDefined();
      expect(promoteBtn?.classList.contains('z-btn--primary')).toBe(true);
      expect(promoteBtn?.disabled).toBe(false);

      promoteBtn?.click();
      expect(onPromote).toHaveBeenCalledTimes(1);

      renderPanel({
        run: makeRun({ kind: 'auto-loop', status: 'PASSED' }),
        prodPort: 3444,
      });
      expect(root.querySelector('.sd-promote-callout')).toBeNull();
    });

    it('disables promote button and blocks emission while another run is active or promote is starting', () => {
      const onPromote = vi.fn<() => void>();
      component.promoteReadyRun.subscribe(onPromote);

      renderPanel({
        run: makeRun({ kind: 'auto-loop', status: 'READY_TO_PROMOTE' }),
        prodPort: 3333,
        isAnyRunActive: true,
        startingPromote: false,
      });

      const busyRunBtn = findButtonByText('Jetzt auf :3333 promoten');
      expect(busyRunBtn?.disabled).toBe(true);
      expect(busyRunBtn?.getAttribute('aria-busy')).toBeNull();
      busyRunBtn?.click();
      expect(onPromote).not.toHaveBeenCalled();

      renderPanel({
        run: makeRun({ kind: 'auto-loop', status: 'READY_TO_PROMOTE' }),
        prodPort: 3333,
        isAnyRunActive: false,
        startingPromote: true,
      });

      const startingBtn = findButtonByText('Jetzt auf :3333 promoten');
      expect(startingBtn?.disabled).toBe(true);
      expect(startingBtn?.getAttribute('aria-busy')).toBe('true');
      expect(startingBtn?.querySelector('z-spinner')).not.toBeNull();
      startingBtn?.click();
      expect(onPromote).not.toHaveBeenCalled();
    });
  });
});
