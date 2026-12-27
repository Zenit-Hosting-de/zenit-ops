import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
} from 'zenit-ui';
import {
  ACCENT_OPTIONS,
  AccentOption,
  SCHEME_OPTIONS,
  formatThemeStatusSummary,
  isDefaultTheme,
  schemeLabel,
} from './providers-ui.util';

@Component({
  selector: 'app-providers-theme-panel',
  standalone: true,
  imports: [ZPanel, ZPanelActions, ZBadge, ZButton, ZIcon, ZSegment],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './providers-theme-panel.component.html',
  styleUrl: './providers-theme-panel.component.css',
})
export class ProvidersThemePanelComponent {
  readonly scheme = input.required<string>();
  readonly resolvedScheme = input.required<string>();
  readonly accent = input.required<string>();
  readonly schemeOptions = input<readonly ZSegmentOption[]>(SCHEME_OPTIONS);
  readonly accentOptions = input<readonly AccentOption[]>(ACCENT_OPTIONS);

  readonly schemeChange = output<string>();
  readonly accentChange = output<string>();
  readonly resetRequested = output<void>();

  readonly defaultTheme = computed<boolean>(() => isDefaultTheme(this.scheme(), this.accent()));
  readonly statusSummary = computed<string>(() =>
    formatThemeStatusSummary(
      this.scheme(),
      this.resolvedScheme(),
      this.accent(),
      this.accentOptions(),
    ),
  );

  readonly schemeLabel = schemeLabel;
}
