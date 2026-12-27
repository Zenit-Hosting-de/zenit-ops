import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { CodeFilePreview, CodeSearchMatch, LayerConfig } from '../../core/models';
import {
  ExtendedCodeFilePreview,
  PREVIEW_PAGE_SIZE,
  layerBadgeStatus,
  matchKey,
  previewKey,
} from './code-explorer-ui.util';

export interface PreviewOpenRequest {
  file: string;
  layerId: string;
  layerName: string;
  line?: number;
}

export interface MatchEditRequest {
  match: CodeSearchMatch;
  index: number;
}

@Component({
  selector: 'app-code-explorer-search-tab',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './code-explorer-search-tab.component.html',
  styleUrl: './code-explorer-search-tab.component.css',
  host: { class: 'z-stack' },
})
export class CodeExplorerSearchTabComponent {
  readonly workspaceName = input.required<string>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly searchQuery = input.required<string>();
  readonly selectedLayer = input.required<string>();
  readonly searchPathGlob = input.required<string>();
  readonly searchRegex = input.required<boolean>();
  readonly searchCaseSensitive = input.required<boolean>();
  readonly searching = input.required<boolean>();
  readonly searchPerformed = input.required<boolean>();
  readonly lastSearchQuery = input.required<string>();
  readonly lastSearchRegex = input.required<boolean>();
  readonly lastSearchCaseSensitive = input.required<boolean>();
  readonly lastSearchPathGlob = input.required<string>();
  readonly searchError = input.required<string>();
  readonly matches = input.required<readonly CodeSearchMatch[]>();
  readonly dispatchingKey = input.required<string>();
  readonly preview = input<ExtendedCodeFilePreview | null>(null);
  readonly previewStartLine = input.required<number>();
  readonly previewLayerLabel = input.required<string>();
  readonly previewHighlightLine = input<number | null>(null);
  readonly previewRangeLabel = input.required<string>();
  readonly formattedPreviewContent = input.required<string>();
  readonly previewError = input.required<string>();
  readonly loadingPreviewKey = input.required<string>();
  readonly loadingPreviewPage = input.required<boolean>();
  readonly sendingPreviewToAgent = input.required<boolean>();

  readonly searchQueryChange = output<string>();
  readonly selectedLayerChange = output<string>();
  readonly searchPathGlobChange = output<string>();
  readonly searchRegexChange = output<boolean>();
  readonly searchCaseSensitiveChange = output<boolean>();
  readonly searchSubmit = output<void>();
  readonly clearSearch = output<void>();
  readonly openPreview = output<PreviewOpenRequest>();
  readonly editMatchWithAgent = output<MatchEditRequest>();
  readonly sendPreviewToAgent = output<CodeFilePreview>();
  readonly closePreview = output<void>();
  readonly loadPreviewPage = output<number>();
  readonly loadPreviousPreviewPage = output<void>();
  readonly loadNextPreviewPage = output<void>();

  readonly previewPageSize = PREVIEW_PAGE_SIZE;
  readonly matchKey = matchKey;
  readonly previewKey = previewKey;
  readonly layerBadgeStatus = layerBadgeStatus;
}
