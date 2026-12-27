import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ZBadge, ZButton, ZIcon, ZInput, ZInputGroup, ZSelect } from 'zenit-ui';
import { LayerConfig } from '../../core/models';
import {
  CATEGORY_FILTER_CHIPS,
  CategoryFilterValue,
  PRIORITY_FILTER_CHIPS,
  PriorityFilterValue,
} from './tasks-ui.util';

@Component({
  selector: 'app-task-filter-bar',
  standalone: true,
  imports: [FormsModule, ZBadge, ZButton, ZIcon, ZInput, ZInputGroup, ZSelect],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './task-filter-bar.component.html',
  styleUrl: './task-filter-bar.component.css',
})
export class TaskFilterBarComponent {
  readonly searchQuery = input.required<string>();
  readonly categoryFilter = input.required<CategoryFilterValue>();
  readonly priorityFilter = input.required<PriorityFilterValue>();
  readonly layerFilter = input.required<string>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly totalCount = input.required<number>();
  readonly filteredCount = input.required<number>();
  readonly inProgressCount = input.required<number>();
  readonly hasActiveFilters = input.required<boolean>();

  readonly searchQueryChange = output<string>();
  readonly categoryFilterChange = output<CategoryFilterValue>();
  readonly priorityFilterChange = output<PriorityFilterValue>();
  readonly layerFilterChange = output<string>();
  readonly clearFilters = output<void>();

  readonly categoryFilterChips = CATEGORY_FILTER_CHIPS;
  readonly priorityFilterChips = PRIORITY_FILTER_CHIPS;
}
