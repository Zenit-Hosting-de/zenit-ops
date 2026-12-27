import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { ZAlert, ZBadge, ZIcon, ZPanel, ZPanelActions } from 'zenit-ui';
import { PipelineRun, SteuererHubView } from '../../core/models';
import {
  hubDirectEdges,
  hubDispatchStatus,
  hubEdgeBadgeStatus,
  hubMediationEdges,
  hubNodeBadgeStatus,
  hubNodeClass,
  hubRootNode,
  hubSpokeNodes,
  isLayerActiveStatus,
} from './pipeline-format.util';

@Component({
  selector: 'app-pipeline-steuerer-hub',
  imports: [ZAlert, ZBadge, ZIcon, ZPanel, ZPanelActions],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pipeline-steuerer-hub.component.html',
  styleUrl: './pipeline-steuerer-hub.component.css',
})
export class PipelineSteuererHubComponent {
  readonly hubView = input.required<SteuererHubView>();
  readonly run = input<PipelineRun | null>(null);
  readonly hideOrganisatorPlan = input<boolean>(false);

  readonly hubRoot = computed(() => hubRootNode(this.hubView()));
  readonly spokeNodes = computed(() => hubSpokeNodes(this.hubView()));
  readonly directEdges = computed(() => hubDirectEdges(this.hubView()));
  readonly mediationEdges = computed(() => hubMediationEdges(this.hubView()));

  readonly isLayerActiveStatus = isLayerActiveStatus;
  readonly hubNodeBadgeStatus = hubNodeBadgeStatus;
  readonly hubNodeClass = hubNodeClass;
  readonly hubEdgeBadgeStatus = hubEdgeBadgeStatus;

  dispatchStatus(nodeId: string): string {
    return hubDispatchStatus(this.hubView(), nodeId);
  }
}
