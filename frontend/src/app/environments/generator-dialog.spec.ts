import { TestBed } from '@angular/core/testing';
import { TRANSLOCO_TRANSPILER, TranslocoTestingModule } from '@jsverse/transloco';
import { provideTranslocoMessageformat } from '@jsverse/transloco-messageformat';

import { Environment, EnvironmentApi, Generator, GeneratorPlan } from '../core/backend/environment-api';
import { SafeMessageFormatTranspiler } from '../core/i18n/safe-transpiler';
import { GeneratorDialog, fillParams } from './generator-dialog';
import { HostsStore } from '../hosts/hosts.store';
import { signal } from '@angular/core';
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
  const made: { generator?: Generator; deleteRemoved?: boolean; from?: unknown[]; model?: string } = {};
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
    planGenerator: async (g: Generator): Promise<GeneratorPlan> =>
      g.host ? { create: ['GKE shop-prd prd'], update: [], adopt: [], delete: [], hosts: ['bastion-shop-prd'] } : { create: ['GKE pay qat'], update: ['GKE shop prd'], adopt: [], delete: [], hosts: [] },
    generatorFromModel: async (text: string) => {
      made.model = text;
      return {
        id: '',
        name: 'DigitalOcean Kubernetes',
        params: ['cluster'],
        rows: [{ cluster: 'shop-prd' }],
        template: { name: 'DOKS {{cluster}}', description: '', login: {}, remote: {}, tunnelIds: [], localKube: {} },
      } as unknown as Generator;
    },
    generatorPresets: async () => [
      { id: 'environment-models/k3s', name: 'k3s on a server', description: 'One terminal per server.', source: 'Environment models', generator: { name: 'k3s', params: ['server'], rows: [{ server: 'a' }], template: { name: 'k3s {{server}}' } } as unknown as Generator },
      {
        id: 'gke',
        generator: {
          id: '',
          name: 'GKE {{project}} {{stage}}',
          params: ['stage', 'project', 'jumpHost', 'jumpAddress', 'port'],
          rows: [{ stage: 'prd', project: 'shop-prd', jumpHost: 'bastion-shop-prd', jumpAddress: '10.0.0.12', port: '10900' }],
          template: { name: 'GKE {{project}} {{stage}}', description: '', login: {}, remote: {}, tunnelIds: ['{{jumpHost}} SOCKS {{port}}'], localKube: {} },
          tunnel: { host: '{{jumpHost}}', port: '{{port}}', name: '{{jumpHost}} SOCKS {{port}}' },
          host: { name: '{{jumpHost}}', address: '{{jumpAddress}}' },
        } as unknown as Generator,
      },
    ],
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
    const inputs = [...el.querySelectorAll<HTMLInputElement>('.row-fields input')];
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

  it('starts from a built-in model when there is no environment', async () => {
    const fixture = TestBed.createComponent(GeneratorDialog);
    fixture.componentRef.setInput('environments', []);
    await settle(fixture);
    const el = fixture.nativeElement as HTMLElement;

    // 1: the model is the only way to start, GKE is there.
    expect((el.querySelector('input[name=origin][value=environment]') as HTMLInputElement).disabled).toBe(true);
    expect(el.textContent).toContain('Google GKE');
    click(el, 'Next');
    await settle(fixture);

    // 2: its example row, and the generator named after the model.
    expect(el.textContent).toContain('GKE shop-prd prd');
    expect((el.querySelector('input[name=gname]') as HTMLInputElement).value).toBe('Google GKE');
    click(el, 'Next');
    await settle(fixture);

    // 3: the tunnel and the jump host are made by it.
    expect((el.querySelector('input[name=hostOn]') as HTMLInputElement).checked).toBe(true);
    click(el, 'Next');
    await settle(fixture);

    // 4: the preview says the jump host will be saved.
    expect(el.textContent).toContain('Hosts saved: bastion-shop-prd');
    click(el, 'Generate');
    await settle(fixture);
    expect(made.generator?.host?.address).toBe('{{jumpAddress}}');
    expect(made.generator?.id).toBe('');
  });

  it('shows plugin models and starts from a model file', async () => {
    const fixture = TestBed.createComponent(GeneratorDialog);
    fixture.componentRef.setInput('environments', []);
    await settle(fixture);
    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toContain('k3s on a server');
    expect(el.textContent).toContain('From the plugin Environment models');

    (el.querySelector('input[name=origin][value=file]') as HTMLInputElement).click();
    await settle(fixture);
    type(el.querySelector('textarea[name=modelText]') as unknown as HTMLInputElement, 'shellvaneModel: 1');
    await settle(fixture);
    click(el, 'Next');
    await settle(fixture);
    expect(made.model).toBe('shellvaneModel: 1');
    expect(el.textContent).toContain('DOKS shop-prd');
    expect((el.querySelector('input[name=gname]') as HTMLInputElement).value).toBe('DigitalOcean Kubernetes');
  });

  it('uses a jump host this computer has, searched among the saved ones', async () => {
    TestBed.overrideProvider(HostsStore, {
      useValue: { hosts: signal([{ name: 'bastion-shop-prd', hostname: '10.0.0.12' }, { name: 'bastion-pay-qat', hostname: '10.0.0.13' }]), loaded: signal(true), load: async () => undefined },
    });
    const fixture = TestBed.createComponent(GeneratorDialog);
    fixture.componentRef.setInput('environments', []);
    await settle(fixture);
    const el = fixture.nativeElement as HTMLElement;
    click(el, 'Next');
    await settle(fixture);

    // The example row's jump host is saved here: its address is not needed.
    const field = () => el.querySelector<HTMLInputElement>('.host-field app-host-picker input')!;
    expect(field().value).toBe('bastion-shop-prd');
    expect(el.textContent).toContain('Host on this computer');
    const disabled = el.querySelectorAll<HTMLInputElement>('.row-fields input:disabled');
    expect(disabled).toHaveLength(1);
    expect(disabled[0].name).toBe('r0jumpAddress');

    // Typing filters the saved hosts, by name or address; a choice fills the row.
    field().dispatchEvent(new Event('focus'));
    type(field(), '0.13');
    await settle(fixture);
    const options = [...el.querySelectorAll<HTMLElement>('.host-field [role=option]')];
    expect(options.map((o) => o.querySelector('.name')!.textContent)).toEqual(['bastion-pay-qat']);
    options[0].dispatchEvent(new Event('pointerdown'));
    await settle(fixture);
    expect(field().value).toBe('bastion-pay-qat');

    // A name no saved host has: a new host, its address asked.
    type(field(), 'bastion-new');
    await settle(fixture);
    expect(el.textContent).toContain('No saved host matches');
    expect(el.textContent).toContain('New host: saved when generating');
    expect(el.querySelectorAll('.row-fields input:disabled')).toHaveLength(0);

    // The same saved host for every row.
    const all = el.querySelector<HTMLInputElement>('.all-hosts input')!;
    type(all, 'bastion-shop-prd');
    await settle(fixture);
    expect(field().value).toBe('bastion-shop-prd');
    expect(el.textContent).toContain('Host on this computer');

    // Step 3 has no host choice of its own: {{jumpHost}} is the rows'.
    click(el, 'Next');
    await settle(fixture);
    expect(el.querySelector('select')).toBeNull();
    expect(el.textContent).toContain('Jump hosts of the rows: bastion-shop-prd');
  });
});
