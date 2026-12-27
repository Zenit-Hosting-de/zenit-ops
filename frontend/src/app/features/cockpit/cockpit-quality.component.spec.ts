import { TestBed } from '@angular/core/testing';
import type { ComponentFixture } from '@angular/core/testing';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { QualityCheckResult, QualityReport } from '../../core/models';
import { CockpitQualityComponent } from './cockpit-quality.component';
import { formatDurationSec, formatTimestamp } from './cockpit-ui.util';

function makeCheck(overrides: Partial<QualityCheckResult> = {}): QualityCheckResult {
  return {
    id: 'check-pass-1',
    layerId: 'backend',
    layerName: 'Backend API',
    repoPath: '/repos/zenit-ops',
    stack: 'Go',
    name: 'Go Vet',
    command: 'go vet ./...',
    passed: true,
    exitCode: 0,
    durationSec: 3.2,
    output: 'ok ./internal/server',
    ...overrides,
  };
}

function makeReport(overrides: Partial<QualityReport> = {}): QualityReport {
  return {
    id: 'qr-1',
    workspaceId: 'ws-1',
    workspaceName: 'Zenit Ops',
    passed: true,
    totalChecks: 1,
    passedChecks: 1,
    failedChecks: 0,
    durationSec: 12.4,
    createdAt: '2026-12-27T10:00:00Z',
    checks: [],
    ...overrides,
  };
}

function toggleDetails(details: HTMLDetailsElement, open: boolean): void {
  details.open = open;
  details.dispatchEvent(new Event('toggle'));
}

describe('CockpitQualityComponent', () => {
  let fixture: ComponentFixture<CockpitQualityComponent>;
  let component: CockpitQualityComponent;

  const root = (): HTMLElement => fixture.nativeElement as HTMLElement;

  const getEl = <T extends Element = HTMLElement>(selector: string): T | null =>
    root().querySelector<T>(selector);

  const getAll = <T extends Element = HTMLElement>(selector: string): T[] =>
    Array.from(root().querySelectorAll<T>(selector));

  function requireEl<T extends Element = HTMLElement>(selector: string): T {
    const el = getEl<T>(selector);
    expect(el).not.toBeNull();
    if (!el) {
      throw new Error(`Expected element matching "${selector}"`);
    }
    return el;
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CockpitQualityComponent],
    }).compileComponents();

    fixture = TestBed.createComponent(CockpitQualityComponent);
    component = fixture.componentInstance;
    fixture.detectChanges();
  });

  describe('idle and empty states', () => {
    it('renders closed disclosure and idle copy when no quality report is loaded', () => {
      const outerDetails = requireEl<HTMLDetailsElement>('z-disclosure > details');
      const outerSummary = requireEl('z-disclosure > details > summary');

      expect(outerDetails.open).toBe(false);
      expect(outerSummary.textContent).toContain('Qualitäts-Check (Tests & Builds über alle Repos)');
      expect(outerSummary.querySelector('small')).toBeNull();
      expect(getEl('z-alert')).toBeNull();
      expect(getEl('.cp-quality-summary')).toBeNull();
      expect(getEl('.cp-quality-list')).toBeNull();
      expect(getEl('z-empty-state')).toBeNull();
      expect(getEl('.cp-muted-p')?.textContent?.trim()).toBe(
        'Noch kein Qualitäts-Check ausgeführt. Starte oben „Checks starten“, um Tests & Builds über alle Layer zu prüfen.',
      );
    });

    it('displays the outer disclosure summary when provided', () => {
      fixture.componentRef.setInput('summary', 'Bestanden · 6/6 Checks');
      fixture.detectChanges();

      const summaryDetail = requireEl('z-disclosure > details > summary > small');
      expect(summaryDetail.textContent?.trim()).toBe('Bestanden · 6/6 Checks');
    });

    it('renders summary bar and empty state when report contains zero checks', () => {
      const report = makeReport({
        totalChecks: 0,
        passedChecks: 0,
        failedChecks: 0,
        durationSec: 0,
        checks: [],
      });
      fixture.componentRef.setInput('qualityReport', report);
      fixture.detectChanges();

      expect(getEl('.cp-muted-p')).toBeNull();
      expect(getEl('.cp-quality-list')).toBeNull();

      const summaryBar = requireEl('.cp-quality-summary');
      expect(summaryBar.getAttribute('role')).toBe('status');
      expect(summaryBar.classList.contains('cp-quality-summary--failed')).toBe(false);
      expect(summaryBar.textContent).toContain('0 / 0 bestanden');
      expect(summaryBar.textContent).toContain(`Stand: ${formatTimestamp(report.createdAt)}`);

      const emptyState = requireEl('z-empty-state');
      expect(emptyState.querySelector('.z-empty__title')?.textContent?.trim()).toBe(
        'Keine automatischen Checks erkannt',
      );
      expect(emptyState.textContent).toContain(
        'In den verbundenen Repositories wurden keine unterstützten Test- oder Build-Skripte gefunden.',
      );
      expect(requireEl<HTMLButtonElement>('button[zEmptyAction]').textContent?.trim()).toBe(
        'Erneut prüfen',
      );
    });

    it('emits runQualityChecks when clicking the empty-state retry action', () => {
      const onRun = vi.fn<() => void>();
      component.runQualityChecks.subscribe(onRun);

      fixture.componentRef.setInput('qualityReport', makeReport({ checks: [] }));
      fixture.detectChanges();

      requireEl<HTMLButtonElement>('button[zEmptyAction]').click();
      expect(onRun).toHaveBeenCalledTimes(1);
    });
  });

  describe('loading and running state', () => {
    it('shows loading state and suppresses clicks on the empty-state action while running', () => {
      const onRun = vi.fn<() => void>();
      component.runQualityChecks.subscribe(onRun);

      fixture.componentRef.setInput('qualityReport', makeReport({ checks: [] }));
      fixture.componentRef.setInput('runningQuality', true);
      fixture.detectChanges();

      const btn = requireEl<HTMLButtonElement>('button[zEmptyAction]');
      expect(btn.getAttribute('aria-busy')).toBe('true');
      expect(btn.getAttribute('aria-disabled')).toBe('true');
      expect(btn.querySelector('z-spinner')).not.toBeNull();

      btn.click();
      expect(onRun).not.toHaveBeenCalled();
    });

    it('shows loading state and suppresses clicks on the alert retry action while running', () => {
      const onRun = vi.fn<() => void>();
      component.runQualityChecks.subscribe(onRun);

      fixture.componentRef.setInput('qualityError', 'Backend nicht erreichbar');
      fixture.componentRef.setInput('runningQuality', true);
      fixture.detectChanges();

      const btn = requireEl<HTMLButtonElement>('button[zAlertAction]');
      expect(btn.getAttribute('aria-busy')).toBe('true');
      expect(btn.getAttribute('aria-disabled')).toBe('true');
      expect(btn.querySelector('z-spinner')).not.toBeNull();

      btn.click();
      expect(onRun).not.toHaveBeenCalled();
    });

    it('locks all autofix buttons and displays a spinner only on the active check', () => {
      const onAutofix = vi.fn<(check: QualityCheckResult) => void>();
      component.autofixCheck.subscribe(onAutofix);

      const failOne = makeCheck({ id: 'check-fail-1', passed: false, exitCode: 1 });
      const failTwo = makeCheck({ id: 'check-fail-2', passed: false, exitCode: 2 });
      fixture.componentRef.setInput(
        'qualityReport',
        makeReport({
          passed: false,
          totalChecks: 2,
          passedChecks: 0,
          failedChecks: 2,
          checks: [failOne, failTwo],
        }),
      );
      fixture.componentRef.setInput('autofixingCheckId', 'check-fail-1');
      fixture.detectChanges();

      const buttons = getAll<HTMLButtonElement>('article.cp-quality-row button.z-btn--primary');
      expect(buttons).toHaveLength(2);

      expect(buttons[0].disabled).toBe(true);
      expect(buttons[0].getAttribute('aria-busy')).toBe('true');
      expect(buttons[0].getAttribute('aria-disabled')).toBeNull();
      expect(buttons[0].querySelector('z-spinner')).not.toBeNull();

      expect(buttons[1].disabled).toBe(true);
      expect(buttons[1].getAttribute('aria-busy')).toBeNull();
      expect(buttons[1].getAttribute('aria-disabled')).toBeNull();
      expect(buttons[1].querySelector('z-spinner')).toBeNull();

      buttons[0].click();
      buttons[1].click();
      expect(onAutofix).not.toHaveBeenCalled();
    });
  });

  describe('qualityError alert', () => {
    it('renders danger alert with title, icon, message, and emits runQualityChecks on retry', () => {
      const onRun = vi.fn<() => void>();
      component.runQualityChecks.subscribe(onRun);

      fixture.componentRef.setInput('qualityError', 'Zeitüberschreitung beim Ausführen der Checks');
      fixture.detectChanges();

      const alert = requireEl('z-alert');
      expect(alert.classList.contains('z-alert--danger')).toBe(true);
      expect(alert.getAttribute('role')).toBe('alert');
      expect(alert.querySelector('z-icon')).not.toBeNull();
      expect(alert.querySelector('.z-alert__title')?.textContent?.trim()).toBe(
        'Qualitäts-Check fehlgeschlagen',
      );
      expect(alert.querySelector('.z-alert__body')?.textContent).toContain(
        'Zeitüberschreitung beim Ausführen der Checks',
      );

      const retryBtn = requireEl<HTMLButtonElement>('button[zAlertAction]');
      expect(retryBtn.textContent?.trim()).toBe('Erneut versuchen');
      expect(retryBtn.getAttribute('aria-busy')).toBeNull();
      expect(retryBtn.getAttribute('aria-disabled')).toBeNull();

      retryBtn.click();
      expect(onRun).toHaveBeenCalledTimes(1);
    });

    it('renders qualityError alert alongside an existing quality report', () => {
      fixture.componentRef.setInput('qualityError', 'Aktualisierung fehlgeschlagen');
      fixture.componentRef.setInput('qualityReport', makeReport({ checks: [makeCheck()] }));
      fixture.detectChanges();

      expect(getEl('z-alert')).not.toBeNull();
      expect(getEl('.cp-quality-summary')).not.toBeNull();
      expect(getAll('article.cp-quality-row')).toHaveLength(1);
    });
  });

  describe('passing vs failing gate cards', () => {
    it('renders passing summary bar and passing check card without failure chrome or autofix', () => {
      const passCheck = makeCheck({
        id: 'check-pass-1',
        layerName: 'Backend API',
        stack: 'Go',
        name: 'Go Test',
        command: 'go test ./...',
        passed: true,
        durationSec: 4.5,
        output: 'ok ./internal/server 4.5s',
      });
      const report = makeReport({
        passed: true,
        totalChecks: 1,
        passedChecks: 1,
        failedChecks: 0,
        durationSec: 12.4,
        checks: [passCheck],
      });

      fixture.componentRef.setInput('qualityReport', report);
      fixture.detectChanges();

      const summaryBar = requireEl('.cp-quality-summary');
      expect(summaryBar.classList.contains('cp-quality-summary--failed')).toBe(false);
      const summaryBadges = getAll('.cp-quality-summary z-badge');
      expect(summaryBadges).toHaveLength(3);
      expect(summaryBadges[0].classList.contains('z-badge--success')).toBe(true);
      expect(summaryBadges[0].querySelector('.z-badge__dot')).not.toBeNull();
      expect(summaryBadges[0].textContent?.trim()).toBe('Bestanden');
      expect(summaryBadges[1].classList.contains('z-badge--success')).toBe(true);
      expect(summaryBadges[1].textContent?.trim()).toBe('1 / 1 bestanden');
      expect(summaryBadges[2].textContent?.trim()).toBe(`Laufzeit ${formatDurationSec(12.4)}`);
      expect(summaryBar.textContent).not.toContain('fehlgeschlagen');
      expect(summaryBar.textContent).toContain(`Stand: ${formatTimestamp(report.createdAt)}`);

      const row = requireEl('article.cp-quality-row');
      expect(row.classList.contains('cp-quality-row--failed')).toBe(false);
      expect(row.textContent).toContain('Backend API');
      expect(row.textContent).toContain('Go Test');
      expect(row.querySelector('code.cp-cli-cmd')?.textContent?.trim()).toBe('go test ./...');
      expect(row.textContent).toContain(formatDurationSec(4.5));
      expect(row.textContent).not.toContain('Exit ');
      expect(row.querySelector('z-badge.z-badge--info')?.textContent?.trim()).toBe('Go');
      expect(row.querySelector('z-badge.z-badge--success .z-badge__dot')).not.toBeNull();
      expect(row.querySelector('button.z-btn--primary')).toBeNull();

      const innerSummary = requireEl('article.cp-quality-row z-disclosure summary');
      expect(innerSummary.textContent).toContain('Ausgabe anzeigen');
      expect(innerSummary.querySelector('small')?.textContent?.trim()).toBe('go test ./...');
      expect(row.querySelector('pre.ops-pipe-log')?.textContent).toBe('ok ./internal/server 4.5s');
    });

    it('omits stack badge and output disclosure for a passing check without stack or output', () => {
      const barePass = makeCheck({
        id: 'check-bare',
        stack: '',
        output: '',
        passed: true,
      });
      fixture.componentRef.setInput('qualityReport', makeReport({ checks: [barePass] }));
      fixture.detectChanges();

      const row = requireEl('article.cp-quality-row');
      expect(row.querySelector('z-badge.z-badge--info')).toBeNull();
      expect(row.querySelector('z-disclosure')).toBeNull();
    });

    it('renders failing summary bar, failing card details, fallback log, and emits autofixCheck', () => {
      const onAutofix = vi.fn<(check: QualityCheckResult) => void>();
      component.autofixCheck.subscribe(onAutofix);

      const passCheck = makeCheck({ id: 'check-pass-1', passed: true });
      const failWithOutput = makeCheck({
        id: 'check-fail-1',
        layerName: 'Frontend Web',
        stack: 'Angular',
        name: 'Typecheck',
        command: 'npm run typecheck',
        passed: false,
        exitCode: 2,
        durationSec: 18.2,
        output: 'TS2322: Type string is not assignable to type number',
      });
      const failEmptyOutput = makeCheck({
        id: 'check-fail-2',
        layerName: 'CLI',
        stack: 'Go',
        name: 'Lint',
        command: 'go vet ./cmd/...',
        passed: false,
        exitCode: 1,
        durationSec: 1.5,
        output: '',
      });
      const report = makeReport({
        passed: false,
        totalChecks: 3,
        passedChecks: 1,
        failedChecks: 2,
        durationSec: 75,
        checks: [passCheck, failWithOutput, failEmptyOutput],
      });

      fixture.componentRef.setInput('qualityReport', report);
      fixture.detectChanges();

      const summaryBar = requireEl('.cp-quality-summary');
      expect(summaryBar.classList.contains('cp-quality-summary--failed')).toBe(true);
      const summaryBadges = getAll('.cp-quality-summary z-badge');
      expect(summaryBadges).toHaveLength(4);
      expect(summaryBadges[0].classList.contains('z-badge--danger')).toBe(true);
      expect(summaryBadges[0].querySelector('.z-badge__dot')).not.toBeNull();
      expect(summaryBadges[0].textContent?.trim()).toBe('Fehlgeschlagen');
      expect(summaryBadges[1].classList.contains('z-badge--warning')).toBe(true);
      expect(summaryBadges[1].textContent?.trim()).toBe('1 / 3 bestanden');
      expect(summaryBadges[2].classList.contains('z-badge--danger')).toBe(true);
      expect(summaryBadges[2].textContent?.trim()).toBe('2 fehlgeschlagen');
      expect(summaryBadges[3].textContent?.trim()).toBe(`Laufzeit ${formatDurationSec(75)}`);

      const rows = getAll('article.cp-quality-row');
      expect(rows).toHaveLength(3);
      expect(rows[0].classList.contains('cp-quality-row--failed')).toBe(false);
      expect(rows[1].classList.contains('cp-quality-row--failed')).toBe(true);
      expect(rows[2].classList.contains('cp-quality-row--failed')).toBe(true);

      expect(rows[1].textContent).toContain('Frontend Web');
      expect(rows[1].querySelector('z-badge.z-badge--info')?.textContent?.trim()).toBe('Angular');
      expect(rows[1].querySelector('z-badge.z-badge--danger .z-badge__dot')).not.toBeNull();
      expect(rows[1].textContent).toContain('Exit 2');
      expect(rows[1].querySelector('z-disclosure summary')?.textContent).toContain(
        'Fehlerausgabe anzeigen',
      );
      expect(rows[1].querySelector('pre.ops-pipe-log')?.textContent).toBe(
        'TS2322: Type string is not assignable to type number',
      );

      expect(rows[2].querySelector('z-disclosure')).not.toBeNull();
      expect(rows[2].querySelector('pre.ops-pipe-log')?.textContent).toBe(
        '(Keine Konsolenausgabe erfasst)',
      );

      const fixBtn = rows[1].querySelector<HTMLButtonElement>('button.z-btn--primary');
      expect(fixBtn).not.toBeNull();
      expect(fixBtn?.disabled).toBe(false);
      expect(fixBtn?.getAttribute('aria-busy')).toBeNull();
      expect(fixBtn?.textContent).toContain('Mit KI fixen');
      fixBtn?.click();

      expect(onAutofix).toHaveBeenCalledTimes(1);
      expect(onAutofix).toHaveBeenCalledWith(failWithOutput);
    });
  });

  describe('disclosure toggles and outputs', () => {
    it('reflects the open input and emits openChange when toggled open and closed', () => {
      const emitted: boolean[] = [];
      component.openChange.subscribe((value) => emitted.push(value));

      const outerDetails = requireEl<HTMLDetailsElement>('z-disclosure > details');
      expect(outerDetails.open).toBe(false);

      toggleDetails(outerDetails, true);
      expect(emitted).toEqual([true]);

      fixture.componentRef.setInput('open', true);
      fixture.detectChanges();
      expect(outerDetails.open).toBe(true);

      toggleDetails(outerDetails, false);
      expect(emitted).toEqual([true, false]);
    });

    it('tracks expandedChecks via isCheckOpen and emits checkOutputOpenChange payloads', () => {
      const emitted: Array<{ checkId: string; open: boolean }> = [];
      component.checkOutputOpenChange.subscribe((event) => emitted.push(event));

      const first = makeCheck({ id: 'check-1', passed: true, output: 'line 1' });
      const second = makeCheck({ id: 'check-2', passed: false, exitCode: 1, output: 'err 1' });

      fixture.componentRef.setInput(
        'qualityReport',
        makeReport({
          passed: false,
          totalChecks: 2,
          passedChecks: 1,
          failedChecks: 1,
          checks: [first, second],
        }),
      );
      fixture.componentRef.setInput('expandedChecks', { 'check-2': true });
      fixture.detectChanges();

      expect(component.isCheckOpen(first)).toBe(false);
      expect(component.isCheckOpen(second)).toBe(true);

      const innerDetails = getAll<HTMLDetailsElement>('article.cp-quality-row z-disclosure > details');
      expect(innerDetails).toHaveLength(2);
      expect(innerDetails[0].open).toBe(false);
      expect(innerDetails[1].open).toBe(true);

      toggleDetails(innerDetails[0], true);
      toggleDetails(innerDetails[1], false);

      expect(emitted).toEqual([
        { checkId: 'check-1', open: true },
        { checkId: 'check-2', open: false },
      ]);
    });
  });
});
