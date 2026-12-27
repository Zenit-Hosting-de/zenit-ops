import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import type { Job, WorkspaceRuntimeState } from './models';
import {
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserNavigateResult,
  BrowserNetworkError,
  BrowserPageAuditReport,
  BrowserStatusInfo,
  BrowserTestRunResult,
  BrowserTestScenario,
} from './browser.models';

@Injectable({ providedIn: 'root' })
export class BrowserApiService {
  private readonly http = inject(HttpClient);

  getBrowserStatus(): Promise<BrowserStatusInfo> {
    return firstValueFrom(this.http.get<BrowserStatusInfo>('/api/browser/status'));
  }

  browserNavigate(payload: { url: string; viewportWidth?: number; viewportHeight?: number }): Promise<BrowserNavigateResult> {
    return firstValueFrom(this.http.post<BrowserNavigateResult>('/api/browser/navigate', payload));
  }

  browserScreenshot(fullPage = false): Promise<{ dataUrl: string; savedPath?: string }> {
    return firstValueFrom(
      this.http.post<{ dataUrl: string; savedPath?: string }>('/api/browser/screenshot', { fullPage }),
    );
  }

  browserDOM(maxChars = 4000): Promise<BrowserDOMSnapshot> {
    return firstValueFrom(
      this.http.get<BrowserDOMSnapshot>(`/api/browser/dom?maxChars=${encodeURIComponent(String(maxChars))}`),
    );
  }

  browserClick(selector: string): Promise<{ clicked: string; screenshot?: string }> {
    return firstValueFrom(
      this.http.post<{ clicked: string; screenshot?: string }>('/api/browser/click', { selector }),
    );
  }

  browserType(selector: string, text: string, clear = true): Promise<{ typed: boolean; screenshot?: string }> {
    return firstValueFrom(
      this.http.post<{ typed: boolean; screenshot?: string }>('/api/browser/type', { selector, text, clear }),
    );
  }

  browserEval(expression: string): Promise<{ result: unknown }> {
    return firstValueFrom(this.http.post<{ result: unknown }>('/api/browser/eval', { expression }));
  }

  browserLogs(): Promise<{ console: BrowserConsoleEntry[]; networkErrors: BrowserNetworkError[] }> {
    return firstValueFrom(
      this.http.get<{ console: BrowserConsoleEntry[]; networkErrors: BrowserNetworkError[] }>('/api/browser/logs'),
    );
  }

  browserClose(): Promise<{ closed: boolean }> {
    return firstValueFrom(this.http.post<{ closed: boolean }>('/api/browser/close', {}));
  }

  getBrowserPresets(baseUrl = 'http://127.0.0.1:4200'): Promise<{ scenarios: BrowserTestScenario[] }> {
    return firstValueFrom(
      this.http.get<{ scenarios: BrowserTestScenario[] }>(
        `/api/browser/presets?baseUrl=${encodeURIComponent(baseUrl)}`,
      ),
    );
  }

  listBrowserTests(workspaceId: string, limit = 20): Promise<{ runs: BrowserTestRunResult[] }> {
    return firstValueFrom(
      this.http.get<{ runs: BrowserTestRunResult[] }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/tests?limit=${encodeURIComponent(String(limit))}`,
      ),
    );
  }

  runBrowserTest(workspaceId: string, scenario: BrowserTestScenario): Promise<{ run: BrowserTestRunResult }> {
    return firstValueFrom(
      this.http.post<{ run: BrowserTestRunResult }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/test`,
        scenario,
      ),
    );
  }

  launchBrowserTestAgent(
    workspaceId: string,
    payload: {
      url: string;
      focus?: string;
      layerId?: string;
      provider?: string;
      model?: string;
      effort?: string;
      runSmokeFirst?: boolean;
    },
  ): Promise<{ job: Job; smokeRun?: BrowserTestRunResult; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; smokeRun?: BrowserTestRunResult; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/qa-agent`,
        payload,
      ),
    );
  }

  runBrowserAudit(url = ''): Promise<BrowserPageAuditReport> {
    return firstValueFrom(
      this.http.post<BrowserPageAuditReport>('/api/browser/audit', { url }),
    );
  }

  fixBrowserAuditWithAI(
    workspaceId: string,
    payload: { report: BrowserPageAuditReport; focus?: string; provider?: string; model?: string },
  ): Promise<{ job: Job; runtime: WorkspaceRuntimeState }> {
    return firstValueFrom(
      this.http.post<{ job: Job; runtime: WorkspaceRuntimeState }>(
        `/api/workspaces/${encodeURIComponent(workspaceId)}/browser/audit-fix`,
        payload,
      ),
    );
  }
}
