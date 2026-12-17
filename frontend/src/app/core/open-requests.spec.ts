import { TestBed } from '@angular/core/testing';
import { signal } from '@angular/core';

import { ControlApi } from './backend/control-api';
import { ProcedureApi } from './backend/procedure-api';
import { Navigation } from '../layout/navigation';
import { SessionsStore } from '../sessions/sessions.store';
import { OpenRequests } from './open-requests';

describe('OpenRequests', () => {
  let locals: { program: unknown; extra: unknown }[];
  let revealed: string[];
  let requests: OpenRequests;

  beforeEach(() => {
    locals = [];
    revealed = [];
    TestBed.configureTestingModule({
      providers: [
        { provide: ControlApi, useValue: {} },
        { provide: ProcedureApi, useValue: {} },
        { provide: Navigation, useValue: { view: signal('hosts'), openFiles: () => undefined } },
        {
          provide: SessionsStore,
          useValue: {
            openLocal: async (program: unknown, extra: unknown) => {
              locals.push({ program, extra });
              return 1;
            },
            revealSession: (id: string) => {
              revealed.push(id);
              return true;
            },
          },
        },
      ],
    });
    requests = TestBed.inject(OpenRequests);
  });

  it('opens a shell of this computer in the folder another app asks for', () => {
    requests.open({ kind: 'local', hostId: '', name: '', spec: '', path: '/Users/alice/Projects', app: 'Filo' });
    expect(locals).toEqual([{ program: undefined, extra: { dir: '/Users/alice/Projects', app: 'Filo' } }]);
  });

  it("brings the app's pane forward", () => {
    requests.open({ kind: 'focus', hostId: '', name: '', spec: '', path: '', sessionId: 's1' });
    expect(revealed).toEqual(['s1']);
    expect(locals).toEqual([]);
  });
});
