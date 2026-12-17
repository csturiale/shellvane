import { Injectable, computed, inject, signal } from '@angular/core';

import { FileClientApi } from '../core/backend/file-client-api';
import type { FileClientRequest } from '../core/backend/file-client-api';

/**
 * Other apps on this computer (a file manager) asking to open a host's
 * files through Shellvane, waiting for the user's answer
 * (docs/adr/0008-file-clients.md).
 */
@Injectable({ providedIn: 'root' })
export class FileClientsStore {
  private readonly api = inject(FileClientApi);
  readonly requests = signal<FileClientRequest[]>([]);
  /** The request shown now (the oldest). */
  readonly current = computed(() => this.requests()[0] ?? null);

  private started = false;

  /** Listens for requests (main window only). */
  start(): void {
    if (this.started) {
      return;
    }
    this.started = true;
    this.api.onRequest((r) => this.requests.update((list) => (list.some((x) => x.id === r.id) ? list : [...list, r])));
    this.api.onClosed((id) => this.drop(id));
    this.api
      .pending()
      .then((waiting) => this.requests.update((list) => [...list, ...waiting.filter((r) => !list.some((x) => x.id === r.id))]))
      .catch(() => undefined); // No backend (tests, browser preview).
  }

  answer(id: string, allow: boolean): void {
    this.drop(id);
    this.api.answer(id, allow).catch(() => undefined);
  }

  private drop(id: string): void {
    this.requests.update((list) => list.filter((r) => r.id !== id));
  }
}
