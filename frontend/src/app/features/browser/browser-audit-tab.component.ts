import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import {
  ZAlert,
  ZAlertAction,
  ZBadge,
  ZButton,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZPanelActions,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import {
  BrowserAuditFinding,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  Workspace,
} from '../../core/models';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import {
  AuditFindingCounts,
  AuditSeverityFilter,
  QUICK_URLS,
  auditCategoryLabel,
  auditGradeBadgeStatus,
  auditGradeTone,
  auditSeverityBadgeStatus,
  auditSeverityLabel,
  clampPercent,
  countAuditFindings,
  filterAndSortAuditFindings,
  formatTimestamp,
} from './browser.constants';

@Component({
  selector: 'app-browser-audit-tab',
  imports: [
    FormsModule,
    RouterLink,
    ZAlert,
    ZAlertAction,
    ZBadge,
    ZButton,
    ZEmptyAction,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZMetric,
    ZMetrics,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './browser-audit-tab.component.html',
  styleUrl: './browser-audit-tab.component.css',
})
export class BrowserAuditTabComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);
  private readonly router = inject(Router);

  readonly workspace = input<Workspace | null>(null);
  readonly status = input<BrowserStatusInfo | null>(null);
  readonly targetUrl = input.required<string>();
  readonly auditUrl = input.required<string>();
  readonly auditReport = input<BrowserPageAuditReport | null>(null);
  readonly auditError = input<string>('');
  readonly auditSeverityFilter = input<AuditSeverityFilter>('all');
  readonly auditFixFocus = input<string>('');

  readonly auditUrlChange = output<string>();
  readonly quickUrlSelect = output<string>();
  readonly auditReportChange = output<BrowserPageAuditReport | null>();
  readonly auditErrorChange = output<string>();
  readonly auditSeverityFilterChange = output<AuditSeverityFilter>();
  readonly auditFixFocusChange = output<string>();
  readonly adoptSelector = output<string>();
  readonly refreshStatusQuietRequest = output<void>();
  readonly refreshInspectorRequest = output<void>();
  readonly refreshWorkspacesRequest = output<void>();

  readonly quickUrls = QUICK_URLS;

  readonly runningAudit = signal<boolean>(false);
  readonly fixingAuditWithAI = signal<boolean>(false);

  readonly auditGradeTone = auditGradeTone;
  readonly auditGradeBadgeStatus = auditGradeBadgeStatus;
  readonly auditSeverityBadgeStatus = auditSeverityBadgeStatus;
  readonly auditSeverityLabel = auditSeverityLabel;
  readonly auditCategoryLabel = auditCategoryLabel;
  readonly clampPercent = clampPercent;
  readonly formatTimestamp = formatTimestamp;

  readonly auditFindingCounts = computed<AuditFindingCounts>(() =>
    countAuditFindings(this.auditReport()?.findings ?? []),
  );

  readonly filteredAuditFindings = computed<BrowserAuditFinding[]>(() =>
    filterAndSortAuditFindings(
      this.auditReport()?.findings ?? [],
      this.auditSeverityFilter(),
    ),
  );

  async runPageAudit(useActivePage = false): Promise<void> {
    if (this.runningAudit()) return;

    const target = useActivePage
      ? ''
      : this.auditUrl().trim() || this.targetUrl().trim();

    this.runningAudit.set(true);
    this.auditErrorChange.emit('');
    try {
      const report = await this.api.runBrowserAudit(target);
      this.auditReportChange.emit(report);
      this.auditSeverityFilterChange.emit('all');
      if (report.url) {
        this.auditUrlChange.emit(report.url);
      }
      this.refreshStatusQuietRequest.emit();
      this.refreshInspectorRequest.emit();
      this.toast.success(
        `A11y & Perf Audit abgeschlossen: Note ${report.grade} (${report.overallScore}/100, ${report.findings.length} Befunde).`,
      );
    } catch (err: unknown) {
      const msg = extractError(
        err,
        'A11y & Perf Audit konnte nicht ausgeführt werden.',
      );
      this.auditErrorChange.emit(msg);
      this.toast.error(msg);
    } finally {
      this.runningAudit.set(false);
    }
  }

  async fixAuditWithAI(): Promise<void> {
    const ws = this.workspace();
    const report = this.auditReport();
    if (!ws || !report || this.fixingAuditWithAI()) return;

    this.fixingAuditWithAI.set(true);
    try {
      await this.api.fixBrowserAuditWithAI(ws.id, {
        report,
        focus: this.auditFixFocus().trim() || undefined,
      });
      this.toast.success(
        `KI-Fix für A11y & Perf Audit (${report.findings.length} Befunde) gestartet — weiter zur Mission Control.`,
      );
      this.refreshWorkspacesRequest.emit();
      await this.router.navigate(['/mission-control']);
    } catch (err: unknown) {
      this.toast.error(
        extractError(
          err,
          'KI-Behebung für den Audit-Bericht konnte nicht gestartet werden.',
        ),
      );
    } finally {
      this.fixingAuditWithAI.set(false);
    }
  }

  adoptFindingSelector(selector: string): void {
    this.adoptSelector.emit(selector);
  }

  async copyText(text: string, label: string): Promise<void> {
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } else {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }
}
