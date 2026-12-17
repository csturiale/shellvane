import { TestBed } from '@angular/core/testing';

import { FileClientApi } from '../core/backend/file-client-api';
import type { FileClientRequest } from '../core/backend/file-client-api';
import { FileClientsStore } from './file-clients.store';

const req = (id: string): FileClientRequest => ({
  id,
  client: 'Filo',
  hostId: 'h1',
  host: 'shop-prd-web-01',
  group: 'shop-prd',
  address: 'a123456@10.0.0.12',
  expires: '',
});

describe('FileClientsStore', () => {
  let onRequest: (r: FileClientRequest) => void;
  let onClosed: (id: string) => void;
  let answers: [string, boolean][];

  beforeEach(() => {
    answers = [];
    TestBed.configureTestingModule({
      providers: [
        {
          provide: FileClientApi,
          useValue: {
            pending: async () => [req('waiting')],
            answer: async (id: string, allow: boolean) => void answers.push([id, allow]),
            onRequest: (h: (r: FileClientRequest) => void) => ((onRequest = h), () => undefined),
            onClosed: (h: (id: string) => void) => ((onClosed = h), () => undefined),
          },
        },
      ],
    });
  });

  it('queues requests, answers them in order and drops closed ones', async () => {
    const store = TestBed.inject(FileClientsStore);
    store.start();
    await new Promise((r) => setTimeout(r));
    expect(store.current()?.id).toBe('waiting');
    onRequest(req('a'));
    onRequest(req('a'));
    onRequest(req('b'));
    expect(store.requests().map((r) => r.id)).toEqual(['waiting', 'a', 'b']);
    store.answer('waiting', true);
    expect(answers).toEqual([['waiting', true]]);
    expect(store.current()?.id).toBe('a');
    onClosed('a');
    expect(store.current()?.id).toBe('b');
    store.answer('b', false);
    expect(answers).toEqual([
      ['waiting', true],
      ['b', false],
    ]);
    expect(store.current()).toBeNull();
  });
});
