import { Injectable, computed, inject, signal } from '@angular/core';

import { AgentApi } from '../core/backend/agent-api';
import type { AgentRequest } from '../core/backend/agent-api';
import { readPreference, writePreference } from '../core/preferences';

const KEY = 'agents.enabled';

/** The command an agent runs Shellvane's MCP server with. */
export const MCP_COMMAND = 'shellvane-cli mcp';

/**
 * AI agents (docs/adr/0007-ai-agents.md): whether they may use Shellvane,
 * and the commands they ask to run, waiting for the user's answer.
 */
@Injectable({ providedIn: 'root' })
export class AgentsStore {
  private readonly api = inject(AgentApi);
  readonly enabled = signal(readPreference(KEY) === 'on');
  readonly requests = signal<AgentRequest[]>([]);
  /** The request shown now (the oldest). */
  readonly current = computed(() => this.requests()[0] ?? null);

  private started = false;

  /** Sends the preference to the app and listens for requests (main window only). */
  start(): void {
    if (this.started) {
      return;
    }
    this.started = true;
    this.api.onRequest((r) => this.requests.update((list) => (list.some((x) => x.id === r.id) ? list : [...list, r])));
    this.api.onClosed((id) => this.drop(id));
    this.api
      .setEnabled(this.enabled())
      .then(() => this.api.pending())
      .then((waiting) => this.requests.update((list) => [...list, ...waiting.filter((r) => !list.some((x) => x.id === r.id))]))
      .catch(() => undefined); // No backend (tests, browser preview).
  }

  setEnabled(on: boolean): void {
    this.enabled.set(on);
    writePreference(KEY, on ? 'on' : 'off');
    this.api.setEnabled(on).catch(() => undefined);
  }

  answer(id: string, run: boolean): void {
    this.drop(id);
    this.api.answer(id, run).catch(() => undefined);
  }

  private drop(id: string): void {
    this.requests.update((list) => list.filter((r) => r.id !== id));
  }
}
