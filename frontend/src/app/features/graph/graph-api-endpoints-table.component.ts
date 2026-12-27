import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZIcon,
  ZNum,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { APICallerInfo, APIEndpointConnection } from '../../core/graph-intel-api.service';
import {
  endpointStatusBadge,
  statusShortLabel,
  verbPillClass,
} from './graph-api-connections.util';
import { formatInt, shortPath } from './graph-ui.util';

@Component({
  selector: 'app-graph-api-endpoints-table',
  imports: [
    ZPanel,
    ZPanelActions,
    ZButton,
    ZBadge,
    ZIcon,
    ZTableContainer,
    ZTable,
    ZNum,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-api-endpoints-table.component.html',
  styleUrl: './graph-api-endpoints-table.component.css',
})
export class GraphApiEndpointsTableComponent {
  readonly endpoints = input.required<APIEndpointConnection[]>();
  readonly totalCount = input<number>(0);
  readonly selectedEndpointId = input<string>('');

  readonly selectEndpoint = output<APIEndpointConnection>();
  readonly openApiStudio = output<APIEndpointConnection>();
  readonly checkWithArchitect = output<APIEndpointConnection>();

  readonly endpointStatusBadge = endpointStatusBadge;
  readonly formatInt = formatInt;
  readonly shortPath = shortPath;
  readonly statusShortLabel = statusShortLabel;
  readonly verbPillClass = verbPillClass;

  firstCaller(ep: APIEndpointConnection): APICallerInfo | null {
    const callers = ep.frontendCallers ?? [];
    return callers.length > 0 ? callers[0] : null;
  }

  onRowKeydownEnter(event: Event, ep: APIEndpointConnection): void {
    if (event.target !== event.currentTarget) return;
    this.selectEndpoint.emit(ep);
  }

  onRowKeydownSpace(event: Event): void {
    if (event.target !== event.currentTarget) return;
    event.preventDefault();
  }

  onRowKeyupSpace(event: Event, ep: APIEndpointConnection): void {
    if (event.target !== event.currentTarget) return;
    this.selectEndpoint.emit(ep);
  }
}
