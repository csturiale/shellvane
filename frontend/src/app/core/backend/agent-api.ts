import { Injectable } from '@angular/core';
import { Events } from '@wailsio/runtime';

import { AgentService } from '../../../../bindings/github.com/csturiale/shellvane/app';
import type { AgentRequest } from '../../../../bindings/github.com/csturiale/shellvane/app';
import { AgentClosed, AgentRequest as AgentRequestEvent } from '../../../../bindings/events';

export type { AgentRequest };

/** AI agents' commands waiting for approval. Tests replace this class with a fake. */
@Injectable({ providedIn: 'root' })
export class AgentApi {
  setEnabled(on: boolean): Promise<void> {
    return AgentService.SetEnabled(on);
  }
  async pending(): Promise<AgentRequest[]> {
    return (await AgentService.Pending()) ?? [];
  }
  answer(id: string, run: boolean): Promise<void> {
    return AgentService.Answer(id, run);
  }
  onRequest(handler: (r: AgentRequest) => void): () => void {
    return Events.On(AgentRequestEvent, (ev) => handler(ev.data));
  }
  onClosed(handler: (id: string) => void): () => void {
    return Events.On(AgentClosed, (ev) => handler(ev.data));
  }
}
