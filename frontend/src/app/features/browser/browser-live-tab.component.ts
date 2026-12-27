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
import {
  ZBadge,
  ZButton,
  ZCheckbox,
  ZDisclosure,
  ZEmptyAction,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { ApiService } from '../../core/api.service';
import { DeepBrowserNetworkError } from '../../core/devops-deep-api.service';
import {
  BrowserConsoleEntry,
  BrowserDOMSnapshot,
  BrowserInteractiveElement,
  BrowserNavigateResult,
  BrowserStatusInfo,
} from '../../core/models';
import { copyToClipboard } from '../../core/utils/clipboard.util';
import { extractError } from '../../core/utils/error.util';
import {
  DevToolsSubTab,
  QUICK_URLS,
  VIEWPORT_PRESETS,
  ViewportPreset,
  ViewportPresetId,
  consoleLevelStatus,
  domElementLabel,
  filterDomElements,
  formatBodySize,
  formatJson,
  formatResponseBodyPreview,
  formatTime,
  getViewportPreset,
  isConsoleError,
  isConsoleWarning,
  networkResponseBody,
  networkStatusBadge,
  safeScreenshotDataUrl,
} from './browser.constants';

@Component({
  selector: 'app-browser-live-tab',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZEmptyAction,
    ZField,
    ZInput,
    ZSelect,
    ZCheckbox,
    ZIcon,
    ZSegment,
    ZDisclosure,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './browser-live-tab.component.html',
  styleUrl: './browser-live-tab.component.css',
})
export class BrowserLiveTabComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ZToast);

  readonly status = input<BrowserStatusInfo | null>(null);
  readonly targetUrl = input.required<string>();
  readonly viewportPreset = input.required<ViewportPresetId>();
  readonly fullPageScreenshot = input<boolean>(false);
  readonly takingScreenshot = input<boolean>(false);
  readonly loadingInspector = input<boolean>(false);
  readonly screenshotUrl = input<string>('');
  readonly dom = input<BrowserDOMSnapshot | null>(null);
  readonly domFilter = input<string>('');
  readonly consoleLogs = input<readonly BrowserConsoleEntry[]>([]);
  readonly networkErrors = input<readonly DeepBrowserNetworkError[]>([]);
  readonly devToolsTab = input.required<DevToolsSubTab>();
  readonly actionSelector = input<string>('');
  readonly typeText = input<string>('');
  readonly clearBeforeType = input<boolean>(true);
  readonly evalExpression = input<string>('document.title');
  readonly evalResultText = input<string>('');

  readonly targetUrlChange = output<string>();
  readonly quickUrlSelect = output<string>();
  readonly viewportPresetChange = output<ViewportPresetId>();
  readonly fullPageScreenshotChange = output<boolean>();
  readonly devToolsTabChange = output<DevToolsSubTab>();
  readonly domFilterChange = output<string>();
  readonly actionSelectorChange = output<string>();
  readonly typeTextChange = output<string>();
  readonly clearBeforeTypeChange = output<boolean>();
  readonly evalExpressionChange = output<string>();
  readonly evalResultTextChange = output<string>();
  readonly takeScreenshotRequest = output<void>();
  readonly refreshInspectorRequest = output<void>();
  readonly refreshStatusQuietRequest = output<void>();
  readonly screenshotCaptured = output<string>();
  readonly navigated = output<{ url: string; result: BrowserNavigateResult }>();

  readonly quickUrls = QUICK_URLS;
  readonly viewportPresets = VIEWPORT_PRESETS;

  readonly navigating = signal<boolean>(false);
  readonly clicking = signal<boolean>(false);
  readonly typing = signal<boolean>(false);
  readonly evaluating = signal<boolean>(false);

  readonly domElementLabel = domElementLabel;
  readonly isConsoleError = isConsoleError;
  readonly isConsoleWarning = isConsoleWarning;
  readonly consoleLevelStatus = consoleLevelStatus;
  readonly networkStatusBadge = networkStatusBadge;
  readonly networkResponseBody = networkResponseBody;
  readonly safeScreenshotDataUrl = safeScreenshotDataUrl;
  readonly formatBodySize = formatBodySize;
  readonly formatResponseBodyPreview = formatResponseBodyPreview;
  readonly formatTime = formatTime;

  readonly activeViewport = computed<ViewportPreset>(() =>
    getViewportPreset(this.viewportPreset()),
  );

  readonly devToolsTabOptions = computed<readonly ZSegmentOption[]>(() => [
    {
      value: 'dom',
      label: `Interaktive Elemente (${this.dom()?.elements?.length ?? 0})`,
    },
    {
      value: 'console',
      label: `Console & JS-Fehler (${this.consoleLogs().length})`,
    },
    {
      value: 'network',
      label: `Netzwerk-Fehler (${this.networkErrors().length})`,
    },
  ]);

  readonly filteredDomElements = computed<BrowserInteractiveElement[]>(() =>
    filterDomElements(this.dom()?.elements ?? [], this.domFilter()),
  );

  onViewportPresetChange(value: string): void {
    if (value === 'desktop' || value === 'tablet' || value === 'mobile') {
      this.viewportPresetChange.emit(value);
    }
  }

  onDevToolsTabChange(value: string): void {
    if (value === 'dom' || value === 'console' || value === 'network') {
      this.devToolsTabChange.emit(value);
    }
  }

  pickDomSelector(el: BrowserInteractiveElement): void {
    this.actionSelectorChange.emit(el.selector);
    this.toast.info(`Selektor übernommen: ${el.selector}`);
  }

  async navigate(): Promise<void> {
    const url = this.targetUrl().trim();
    if (!url || this.navigating()) return;

    const vp = this.activeViewport();
    this.navigating.set(true);
    try {
      const res = await this.api.browserNavigate({
        url,
        viewportWidth: vp.width,
        viewportHeight: vp.height,
      });
      this.navigated.emit({ url, result: res });
      if (res.screenshot) {
        this.screenshotCaptured.emit(res.screenshot);
      }
      this.refreshInspectorRequest.emit();
      this.refreshStatusQuietRequest.emit();
      if (!res.screenshot) {
        await this.captureScreenshotSilently();
      }
      this.toast.success(`Seite geladen: ${res.title || res.url}`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `URL „${url}“ konnte nicht geöffnet werden.`),
      );
    } finally {
      this.navigating.set(false);
    }
  }

  async clickElement(): Promise<void> {
    const selector = this.actionSelector().trim();
    if (!selector || this.clicking()) return;

    this.clicking.set(true);
    try {
      const res = await this.api.browserClick(selector);
      if (res.screenshot) {
        this.screenshotCaptured.emit(res.screenshot);
      } else {
        await this.captureScreenshotSilently();
      }
      this.refreshInspectorRequest.emit();
      this.refreshStatusQuietRequest.emit();
      this.toast.success(`Geklickt: ${res.clicked || selector}`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Klick auf „${selector}“ fehlgeschlagen.`),
      );
    } finally {
      this.clicking.set(false);
    }
  }

  async typeIntoElement(): Promise<void> {
    const selector = this.actionSelector().trim();
    if (!selector || this.typing()) return;

    this.typing.set(true);
    try {
      const res = await this.api.browserType(
        selector,
        this.typeText(),
        this.clearBeforeType(),
      );
      if (res.screenshot) {
        this.screenshotCaptured.emit(res.screenshot);
      } else {
        await this.captureScreenshotSilently();
      }
      this.refreshInspectorRequest.emit();
      this.refreshStatusQuietRequest.emit();
      this.toast.success(`Text in „${selector}“ eingegeben.`);
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, `Eingabe in „${selector}“ fehlgeschlagen.`),
      );
    } finally {
      this.typing.set(false);
    }
  }

  async runEval(): Promise<void> {
    const expr = this.evalExpression().trim();
    if (!expr || this.evaluating()) return;

    this.evaluating.set(true);
    try {
      const res = await this.api.browserEval(expr);
      this.evalResultTextChange.emit(formatJson(res.result));
      this.refreshInspectorRequest.emit();
      this.refreshStatusQuietRequest.emit();
      this.toast.success('JavaScript-Ausdruck ausgeführt.');
    } catch (err: unknown) {
      this.toast.error(
        extractError(err, 'JavaScript-Ausführung fehlgeschlagen.'),
      );
    } finally {
      this.evaluating.set(false);
    }
  }

  async copyText(text: string, label: string): Promise<void> {
    const ok = await copyToClipboard(text);
    if (ok) {
      this.toast.success(`${label} in die Zwischenablage kopiert.`);
    } else {
      this.toast.error('Kopieren in die Zwischenablage fehlgeschlagen.');
    }
  }

  private async captureScreenshotSilently(): Promise<void> {
    try {
      const shot = await this.api.browserScreenshot(this.fullPageScreenshot());
      if (shot.dataUrl) {
        this.screenshotCaptured.emit(shot.dataUrl);
      }
    } catch {
      // ignore if browser closed
    }
  }
}
