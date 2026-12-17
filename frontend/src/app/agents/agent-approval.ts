import { Component, DestroyRef, computed, effect, inject, input, signal } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { LucideBot, LucideTriangleAlert } from '@lucide/angular';

import { DangerousCommands } from '../broadcast/dangerous-commands';
import type { AgentRequest } from '../core/backend/agent-api';
import { Modal } from '../shared/modal';
import { AgentsStore } from './agents.store';

/**
 * Asks the user to run or deny a command an AI agent wants to run. Escape
 * and closing deny it; nothing is ever allowed for later.
 */
@Component({
  selector: 'app-agent-approval',
  imports: [TranslocoDirective, Modal, LucideBot, LucideTriangleAlert],
  templateUrl: './agent-approval.html',
  styleUrl: './agent-approval.scss',
})
export class AgentApproval {
  readonly request = input.required<AgentRequest>();
  protected readonly store = inject(AgentsStore);
  private readonly dangerous = inject(DangerousCommands);
  private readonly transloco = inject(TranslocoService);

  protected readonly danger = computed(() => this.dangerous.test(this.request().command));
  protected readonly waiting = computed(() => this.store.requests().length - 1);
  private readonly now = signal(Date.now());
  /** Seconds left before the request is denied unanswered. */
  protected readonly left = computed(() => {
    const until = Date.parse(this.request().expires);
    return Number.isNaN(until) ? null : Math.max(0, Math.round((until - this.now()) / 1000));
  });

  constructor() {
    const timer = setInterval(() => this.now.set(Date.now()), 1000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
    effect(() => this.notify(this.request()));
  }

  protected answer(run: boolean): void {
    this.store.answer(this.request().id, run);
  }

  /** A system notification when the app is not in front: the agent waits. */
  private notify(r: AgentRequest): void {
    if (!('Notification' in globalThis) || Notification.permission !== 'granted' || document.hasFocus()) {
      return;
    }
    try {
      const n = new Notification(this.transloco.translate('agents.approval.notification', { agent: r.agent, host: r.host }), { body: r.command });
      n.onclick = () => globalThis.focus();
    } catch {
      // Not supported by this webview.
    }
  }
}
