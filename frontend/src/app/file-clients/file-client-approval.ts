import { Component, DestroyRef, computed, effect, inject, input, signal } from '@angular/core';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { LucideFolderOpen } from '@lucide/angular';

import type { FileClientRequest } from '../core/backend/file-client-api';
import { Modal } from '../shared/modal';
import { FileClientsStore } from './file-clients.store';

/**
 * Asks the user to let another app open a host's files. Escape and closing
 * deny it; an allowed app keeps the host until Shellvane quits.
 */
@Component({
  selector: 'app-file-client-approval',
  imports: [TranslocoDirective, Modal, LucideFolderOpen],
  templateUrl: './file-client-approval.html',
  styleUrl: './file-client-approval.scss',
})
export class FileClientApproval {
  readonly request = input.required<FileClientRequest>();
  protected readonly store = inject(FileClientsStore);
  private readonly transloco = inject(TranslocoService);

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

  protected answer(allow: boolean): void {
    this.store.answer(this.request().id, allow);
  }

  /** A system notification when the app is not in front: the other app waits. */
  private notify(r: FileClientRequest): void {
    if (!('Notification' in globalThis) || Notification.permission !== 'granted' || document.hasFocus()) {
      return;
    }
    try {
      const n = new Notification(this.transloco.translate('fileClients.approval.notification', { client: r.client, host: r.host }), { body: r.address });
      n.onclick = () => globalThis.focus();
    } catch {
      // Not supported by this webview.
    }
  }
}
