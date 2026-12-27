import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import type { APIEndpointConnection } from '../../core/graph-intel-api.service';
import {
  callerKey,
  endpointStatusBadge,
  isQueryParamMismatched,
  statusLabel,
  verbPillClass,
} from './graph-api-connections.util';
import { formatFileLine } from './graph-ui.util';

@Component({
  selector: 'app-graph-api-endpoint-inspector',
  imports: [ZPanel, ZPanelActions, ZButton, ZBadge, ZAlert, ZIcon],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-api-endpoint-inspector.component.html',
  styleUrl: './graph-api-endpoint-inspector.component.css',
})
export class GraphApiEndpointInspectorComponent {
  readonly endpoint = input.required<APIEndpointConnection>();

  readonly openApiStudio = output<APIEndpointConnection>();
  readonly checkWithArchitect = output<APIEndpointConnection>();
  readonly inspectNode = output<string>();
  readonly closeInspector = output<void>();

  readonly callerKey = callerKey;
  readonly endpointStatusBadge = endpointStatusBadge;
  readonly formatFileLine = formatFileLine;
  readonly isQueryParamMismatched = isQueryParamMismatched;
  readonly statusLabel = statusLabel;
  readonly verbPillClass = verbPillClass;
}
