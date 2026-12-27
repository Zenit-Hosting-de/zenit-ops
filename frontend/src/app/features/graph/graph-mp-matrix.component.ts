import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import {
  ZBadge,
  ZButton,
  ZEmptyState,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import type { CodeGraphSummary } from '../../core/models';
import type {
  MultiProjectCrossLink,
  MultiProjectGraphSummary,
  ProjectDependencyLink,
} from '../../core/graph-intel-api.service';
import { formatInt } from './graph-ui.util';
import { pairKey, stripLayerPrefix } from './graph-mp-util';

@Component({
  selector: 'app-graph-mp-matrix',
  imports: [
    ZPanel,
    ZPanelActions,
    ZBadge,
    ZButton,
    ZEmptyState,
    ZIcon,
    ZTableContainer,
    ZTable,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './graph-mp-matrix.component.html',
  styleUrl: './graph-mp-matrix.component.css',
})
export class GraphMpMatrixComponent {
  readonly multiGraph = input.required<MultiProjectGraphSummary>();
  readonly layerGraphs = input.required<readonly CodeGraphSummary[]>();
  readonly projectMatrix = input.required<readonly ProjectDependencyLink[]>();
  readonly matrixLookup =
    input.required<ReadonlyMap<string, ProjectDependencyLink>>();
  readonly expandedPairs = input.required<ReadonlySet<string>>();

  readonly togglePair = output<string>();
  readonly simulateTarget = output<string>();

  readonly formatInt = formatInt;
  readonly pairKey = pairKey;
  readonly stripLayerPrefix = stripLayerPrefix;

  readonly pairIndexByKey = computed<Map<string, number>>(() => {
    const map = new Map<string, number>();
    this.projectMatrix().forEach((rel, idx) => {
      map.set(pairKey(rel.fromLayer, rel.toLayer), idx);
    });
    return map;
  });

  matrixCell(fromLayer: string, toLayer: string): ProjectDependencyLink | null {
    return this.matrixLookup().get(pairKey(fromLayer, toLayer)) ?? null;
  }

  pairDetailsId(fromLayer: string, toLayer: string): string {
    const idx = this.pairIndexByKey().get(pairKey(fromLayer, toLayer));
    return idx !== undefined ? `gmp-pair-links-${idx}` : '';
  }

  linksForPair(fromLayer: string, toLayer: string): MultiProjectCrossLink[] {
    return (this.multiGraph().crossLayerLinks ?? []).filter(
      (l) => l.fromLayer === fromLayer && l.toLayer === toLayer,
    );
  }
}
