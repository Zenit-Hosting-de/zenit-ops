import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZMetric,
  ZMetrics,
  ZPanel,
  ZSelect,
} from 'zenit-ui';
import type {
  GraphExportResult,
  GraphNode,
  GraphSubgraphResult,
} from '../../core/models';
import { formatInt, shortPath } from './graph-ui.util';
import {
  EXPORT_MAX_NODES_OPTIONS,
  exportExtension,
  SUBGRAPH_HOPS_OPTIONS,
  type ExportClusterBy,
  type ExportFormat,
  type SubgraphDirection,
} from './graph-v3-studio.util';

@Component({
  selector: 'app-graph-v3-export-panel',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZMetric,
    ZMetrics,
    ZPanel,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-v3-export-panel.component.html',
  styleUrl: './graph-v3-export-panel.component.css',
})
export class GraphV3ExportPanelComponent {
  private static nextInstanceId = 0;

  readonly idPrefix = `gv3-export-${++GraphV3ExportPanelComponent.nextInstanceId}`;

  readonly subgraphHopsOptions = SUBGRAPH_HOPS_OPTIONS;
  readonly exportMaxNodesOptions = EXPORT_MAX_NODES_OPTIONS;

  readonly subgraphSeedsInput = input<string>('');
  readonly subgraphDirection = input<SubgraphDirection>('both');
  readonly subgraphHops = input<number>(2);
  readonly extractingSubgraph = input<boolean>(false);
  readonly subgraphError = input<string>('');
  readonly subgraphResult = input<GraphSubgraphResult | null>(null);
  readonly quickSeedSuggestions = input<readonly GraphNode[]>([]);
  readonly availableSubsystems = input<readonly string[]>([]);

  readonly exportFormat = input<ExportFormat>('mermaid');
  readonly exportFocusInput = input<string>('');
  readonly exportSubsystem = input<string>('');
  readonly exportClusterBy = input<ExportClusterBy>('subsystem');
  readonly exportMaxNodes = input<number>(50);
  readonly exportingDiagram = input<boolean>(false);
  readonly exportError = input<string>('');
  readonly exportResult = input<GraphExportResult | null>(null);

  readonly subgraphSeedsInputChange = output<string>();
  readonly subgraphDirectionChange = output<string>();
  readonly subgraphHopsChange = output<number | string>();
  readonly appendSubgraphSeed = output<string>();
  readonly runSubgraphExtract = output<void>();
  readonly emitSubgraphHighlights = output<GraphSubgraphResult>();

  readonly exportFormatChange = output<string>();
  readonly exportClusterByChange = output<string>();
  readonly exportMaxNodesChange = output<number | string>();
  readonly exportFocusInputChange = output<string>();
  readonly exportSubsystemChange = output<string>();
  readonly runDiagramExport = output<void>();

  readonly inspectNode = output<string>();
  readonly copyText = output<{ text: string; label: string }>();
  readonly downloadText = output<{ content: string; filename: string; mimeType: string }>();
  readonly downloadExportedDiagram = output<GraphExportResult>();

  readonly formatInt = formatInt;
  readonly shortPath = shortPath;
  readonly exportExtension = exportExtension;
}
