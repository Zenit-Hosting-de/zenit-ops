import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZIcon,
  ZPanel,
  ZPanelActions,
  ZSelect,
  ZTable,
  ZTableContainer,
} from 'zenit-ui';
import { CodeTodoItem, LayerConfig } from '../../core/models';
import {
  TodoCounts,
  TodoKindFilter,
  layerBadgeStatus,
  toTodoKindFilter,
  todoIdentity,
  todoKey,
  todoKindBadgeStatus,
} from './code-explorer-ui.util';

@Component({
  selector: 'app-code-explorer-todos-tab',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZIcon,
    ZPanel,
    ZPanelActions,
    ZSelect,
    ZTable,
    ZTableContainer,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './code-explorer-todos-tab.component.html',
  styleUrl: './code-explorer-todos-tab.component.css',
  host: { class: 'z-stack' },
})
export class CodeExplorerTodosTabComponent {
  readonly workspaceName = input.required<string>();
  readonly layers = input.required<readonly LayerConfig[]>();
  readonly selectedTodoLayer = input.required<string>();
  readonly todoKindFilter = input.required<TodoKindFilter>();
  readonly scanningTodos = input.required<boolean>();
  readonly todosScanned = input.required<boolean>();
  readonly todoError = input.required<string>();
  readonly todos = input.required<readonly CodeTodoItem[]>();
  readonly filteredTodos = input.required<readonly CodeTodoItem[]>();
  readonly todoCounts = input.required<TodoCounts>();
  readonly creatingTaskKey = input.required<string>();
  readonly fixingTodoKey = input.required<string>();
  readonly createdTaskKeys = input.required<Readonly<Record<string, boolean>>>();

  readonly selectedTodoLayerChange = output<string>();
  readonly todoKindFilterChange = output<TodoKindFilter>();
  readonly scanTodos = output<void>();
  readonly createTaskFromTodo = output<CodeTodoItem>();
  readonly fixTodoImmediately = output<CodeTodoItem>();

  readonly todoKey = todoKey;
  readonly todoIdentity = todoIdentity;
  readonly todoKindBadgeStatus = todoKindBadgeStatus;
  readonly layerBadgeStatus = layerBadgeStatus;

  isTaskCreated(todo: CodeTodoItem): boolean {
    return Boolean(this.createdTaskKeys()[todoIdentity(todo)]);
  }

  onKindFilterChange(value: string): void {
    this.todoKindFilterChange.emit(toTodoKindFilter(value));
  }
}
