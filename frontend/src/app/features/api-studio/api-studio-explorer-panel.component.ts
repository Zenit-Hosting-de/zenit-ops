import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZInput,
  ZInputGroup,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
} from 'zenit-ui';
import { APIEnvironment, DeepSavedAPIRequest } from '../../core/devops-deep-api.service';
import { APIHistoryEntry, DiscoveredRoute } from '../../core/models';
import {
  ExplorerTab,
  ROUTE_METHOD_FILTERS,
  authLabel,
  formatApiStudioNum,
  formatApiStudioTime,
  httpStatusBadge,
  methodBadgeStatus,
  normalizeMethod,
} from './api-studio-ui.util';

@Component({
  selector: 'app-api-studio-explorer-panel',
  imports: [
    FormsModule,
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZSegment,
    ZEmptyState,
    ZInput,
    ZInputGroup,
    ZSelect,
    ZIcon,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './api-studio-explorer-panel.component.html',
  styleUrl: './api-studio-explorer-panel.component.css',
})
export class ApiStudioExplorerPanelComponent {
  readonly loadingState = input.required<boolean>();
  readonly explorerTab = input.required<ExplorerTab>();
  readonly explorerTabOptions = input.required<readonly ZSegmentOption[]>();
  readonly routes = input.required<DiscoveredRoute[]>();
  readonly filteredRoutes = input.required<DiscoveredRoute[]>();
  readonly routeSearch = input.required<string>();
  readonly routeMethodFilter = input.required<string>();
  readonly activeRouteSourceId = input<string | null>(null);
  readonly savedRequests = input.required<DeepSavedAPIRequest[]>();
  readonly filteredSavedRequests = input.required<DeepSavedAPIRequest[]>();
  readonly savedSearch = input.required<string>();
  readonly activeSavedId = input.required<string>();
  readonly deletingSavedId = input.required<string>();
  readonly environments = input.required<APIEnvironment[]>();
  readonly historyEntries = input.required<APIHistoryEntry[]>();
  readonly historySnapshotIds = input.required<ReadonlySet<string>>();

  readonly scan = output<void>();
  readonly explorerTabChange = output<string>();
  readonly routeSearchChange = output<string>();
  readonly routeMethodFilterChange = output<string>();
  readonly selectRoute = output<DiscoveredRoute>();
  readonly savedSearchChange = output<string>();
  readonly loadSaved = output<DeepSavedAPIRequest>();
  readonly deleteSaved = output<DeepSavedAPIRequest>();
  readonly loadHistory = output<APIHistoryEntry>();

  readonly routeMethodFilters = ROUTE_METHOD_FILTERS;

  readonly normalizeMethod = normalizeMethod;
  readonly methodBadgeStatus = methodBadgeStatus;
  readonly httpStatusBadge = httpStatusBadge;
  readonly authLabel = authLabel;
  readonly formatNum = formatApiStudioNum;
  readonly formatTime = formatApiStudioTime;

  environmentNameById(envId?: string): string {
    if (!envId) return '';
    return this.environments().find((e) => e.id === envId)?.name ?? '';
  }

  hasHistorySnapshot(entryId: string): boolean {
    if (!entryId) return false;
    return this.historySnapshotIds().has(entryId);
  }
}
