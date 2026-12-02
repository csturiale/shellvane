import { TestBed } from '@angular/core/testing';
import { TRANSLOCO_TRANSPILER, TranslocoTestingModule } from '@jsverse/transloco';
import { provideTranslocoMessageformat } from '@jsverse/transloco-messageformat';

import { Environment, EnvironmentApi, Generator, GeneratorPlan } from '../core/backend/environment-api';
import { SafeMessageFormatTranspiler } from '../core/i18n/safe-transpiler';
import { GeneratorDialog, fillParams } from './generator-dialog';
import enTranslations from '../../i18n/en.json';

describe('generator rows', () => {
  it('names each row from the parameters, leaving variables as they are', () => {
    expect(fillParams('GKE {{app}} {{ stage }}', { app: 'pay', stage: 'qat' })).toBe('GKE pay qat');
    expect(fillParams('gcloud auth login {{googleEmail}} --project {{project}}', { project: 'prj-pay-qat-002' })).toBe(
      'gcloud auth login {{googleEmail}} --project prj-pay-qat-002',
    );
  });
});

describe('GeneratorDialog', () => {
  const env = { id: 'e1', name: 'GKE shop prd' } as Environment;
  const made: { generator?: Generator; deleteRemoved?: boolean; from?: unknown[] } = {};
  const api = {
    generatorFrom: async (id: string, params: string[], values: Record<string, string>) => {
      made.from = [id, params, values];
      return {
        id: '',
        name: 'GKE shop prd',
        params,
        rows: [values],
        template: { name: 'GKE {{app}} {{stage}}', description: '', login: { prepare: '--project {{project}}' }, remote: { hostId: '{{jump}}' }, tunnelIds: ['{{jump}} SOCKS {{port}}'], localKube: {}, gcloud: '{{stage}}' },
        tunnel: { host: '{{jump}}', port: '{{port}}', name: '{{jump}} SOCKS {{port}}' },
        links: { 'GKE shop prd': { environment: 'e1' } },
      } as unknown as Generator;
    },
    planGenerator: async (): Promise<GeneratorPlan> => ({ create: ['GKE pay qat'], update: ['GKE shop prd'], adopt: [], delete: [] }),
    generate: async (g: Generator, deleteRemoved: boolean) => {
      made.generator = g;
      made.deleteRemoved = deleteRemoved;
      return { ...g, links: { a: {}, b: {} } } as unknown as Generator;
    },
  };

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [
        GeneratorDialog,
        TranslocoTestingModule.forRoot({
          langs: { en: enTranslations },
          translocoConfig: { availableLangs: ['en'], defaultLang: 'en' },
          preloadLangs: true,
        }),
      ],
      providers: [{ provide: EnvironmentApi, useValue: api }, provideTranslocoMessageformat(), { provide: TRANSLOCO_TRANSPILER, useClass: SafeMessageFormatTranspiler }],
    }).compileComponents();
  });

  const settle = async (f: { whenStable(): Promise<unknown>; detectChanges(): void }) => {
    for (let i = 0; i < 3; i++) {
      await f.whenStable();
      f.detectChanges();
    }
  };
  const click = (el: HTMLElement, text: string) => {
    const b = [...el.querySelectorAll('button')].find((x) => x.textContent?.trim() === text || x.getAttribute('aria-label') === text);
    expect(b, `button ${text}`).toBeTruthy();
    b!.click();
  };
  const type = (input: HTMLInputElement | HTMLSelectElement, value: string) => {
    input.value = value;
    input.dispatchEvent(new Event(input instanceof HTMLSelectElement ? 'change' : 'input'));
  };

  it('goes from an environment to generated ones', async () => {
    const fixture = TestBed.createComponent(GeneratorDialog);
    fixture.componentRef.setInput('environments', [env]);
    let generated = -1;
    fixture.componentInstance.generated.subscribe((n) => (generated = n));
    await settle(fixture);
    const el = fixture.nativeElement as HTMLElement;

    // 1: the environment and two values that change.
    expect(el.textContent).toContain('a parameter, {{stage}},');
    type(el.querySelector('select[name=source]')!, 'e1');
    const first = [...el.querySelectorAll<HTMLInputElement>('tbody input')];
    type(first[0], 'app');
    type(first[1], 'shop');
    type(first[2], 'stage');
    type(first[3], 'prd');
    await settle(fixture);
    click(el, 'Next');
    await settle(fixture);
    expect(made.from).toEqual(['e1', ['app', 'stage'], { app: 'shop', stage: 'prd' }]);

    // 2: the parameters are shown highlighted, the first row is there.
    expect([...el.querySelectorAll('.template mark')].map((m) => m.textContent)).toContain('{{project}}');
    expect(el.textContent).toContain('GKE shop prd');
    click(el, 'Duplicate the row');
    await settle(fixture);
    const inputs = [...el.querySelectorAll<HTMLInputElement>('tbody input')];
    type(inputs[2], 'pay'); // second row, app
    type(inputs[3], 'qat'); // second row, stage
    await settle(fixture);
    expect(el.textContent).toContain('GKE pay qat');
    click(el, 'Next');
    await settle(fixture);

    // 3: the tunnel was found in the environment.
    expect((el.querySelector('input[type=checkbox]') as HTMLInputElement).checked).toBe(true);
    click(el, 'Next');
    await settle(fixture);

    // 4: preview, then generate.
    expect(el.textContent).toContain('Created: GKE pay qat');
    click(el, 'Generate');
    await settle(fixture);
    expect(made.generator?.rows).toEqual([
      { app: 'shop', stage: 'prd' },
      { app: 'pay', stage: 'qat' },
    ]);
    expect(made.generator?.tunnel?.port).toBe('{{port}}');
    expect(made.deleteRemoved).toBe(false);
    expect(generated).toBe(2);
  });
});
