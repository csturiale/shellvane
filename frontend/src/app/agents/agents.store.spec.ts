import { TestBed } from '@angular/core/testing';

import { AgentApi } from '../core/backend/agent-api';
import type { AgentRequest } from '../core/backend/agent-api';
import { AgentsStore } from './agents.store';

const req = (id: string): AgentRequest => ({
  id,
  agent: 'ops-agent',
  hostId: 'h1',
  host: 'shop-qat-web-01',
  group: 'shop-qat',
  address: 'alice@10.0.0.12',
  command: 'uptime',
  reason: 'check the load',
  expires: '',
});

describe('AgentsStore', () => {
  let onRequest: (r: AgentRequest) => void;
  let onClosed: (id: string) => void;
  let enabled: boolean[];
  let answers: [string, boolean][];

  beforeEach(() => {
    localStorage.clear();
    enabled = [];
    answers = [];
    TestBed.configureTestingModule({
      providers: [
        {
          provide: AgentApi,
          useValue: {
            setEnabled: async (on: boolean) => void enabled.push(on),
            pending: async () => [req('waiting')],
            answer: async (id: string, run: boolean) => void answers.push([id, run]),
            onRequest: (h: (r: AgentRequest) => void) => ((onRequest = h), () => undefined),
            onClosed: (h: (id: string) => void) => ((onClosed = h), () => undefined),
          },
        },
      ],
    });
  });

  it('is off by default and remembers the choice', () => {
    const store = TestBed.inject(AgentsStore);
    store.start();
    expect(store.enabled()).toBe(false);
    expect(enabled).toEqual([false]);
    store.setEnabled(true);
    expect(enabled).toEqual([false, true]);
    expect(localStorage.getItem('shellvane.agents.enabled')).toBe('on');
  });

  it('queues requests and answers them in order', async () => {
    const store = TestBed.inject(AgentsStore);
    store.start();
    await new Promise((r) => setTimeout(r));
    onRequest(req('a'));
    onRequest(req('a'));
    expect(store.requests().map((r) => r.id)).toEqual(['waiting', 'a']);
    store.answer('waiting', false);
    expect(store.current()?.id).toBe('a');
    onClosed('a');
    expect(store.current()).toBeNull();
    expect(answers).toEqual([['waiting', false]]);
  });
});
