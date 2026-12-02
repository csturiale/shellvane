import { Component, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { LucideCopy, LucidePlus, LucideTrash2 } from '@lucide/angular';

import { Environment, EnvironmentApi, Generator, GeneratorPlan, GeneratorPreset } from '../core/backend/environment-api';
import { TranslatableError, toTranslatableError } from '../core/backend/errors';
import { Modal } from '../shared/modal';

type Step = 'source' | 'rows' | 'tunnel' | 'preview';

/** A part of a template's text: as written, or a {{parameter}}. */
interface Part {
  text: string;
  param: boolean;
}

const PARAM = /\{\{\s*([\w.-]+)\s*\}\}/g;

/** Replaces the {{parameters}} of row in text; other {{names}} stay. */
export function fillParams(text: string, row: Record<string, string | undefined>): string {
  return text.replace(PARAM, (all, name: string) => row[name] ?? all);
}

/**
 * Generates environments from one that works, or from a built-in model: the values that change from
 * one to another become parameters, each row of the grid gives them for
 * one environment, a SOCKS tunnel is made for each, and a preview says what
 * will be created, updated, taken over or deleted.
 */
@Component({
  selector: 'app-generator-dialog',
  imports: [TranslocoDirective, FormsModule, Modal, LucidePlus, LucideCopy, LucideTrash2],
  templateUrl: './generator-dialog.html',
  styleUrls: ['../shared/form.scss', './generator-dialog.scss'],
})
export class GeneratorDialog {
  private readonly api = inject(EnvironmentApi);
  private readonly transloco = inject(TranslocoService);

  /** A saved generator to change, or null for a new one. */
  readonly generator = input<Generator | null>(null);
  readonly environments = input<Environment[]>([]);
  readonly closed = output<void>();
  /** Generated: how many environments it made or updated. */
  readonly generated = output<number>();

  /** Shown in the hint as it is: a parameter in a command. */
  protected readonly paramExample = '{{stage}}';
  protected readonly step = signal<Step>('source');
  protected readonly busy = signal(false);
  protected readonly error = signal<TranslatableError | null>(null);

  // Step 1: a built-in model, or an environment and its values that change.
  protected readonly presets = signal<GeneratorPreset[]>([]);
  protected origin: 'environment' | 'preset' | 'file' = 'environment';
  /** A model file's text, pasted or read from a file. */
  protected modelText = '';
  protected presetId = 'gke';
  protected sourceId = '';
  protected values: { name: string; value: string }[] = [
    { name: '', value: '' },
    { name: '', value: '' },
  ];

  /** How the generator started, for the hints: a model, an environment, or one saved. */
  protected readonly startedFrom = signal<'model' | 'environment' | 'saved'>('saved');

  // The generator being made or changed.
  protected readonly draft = signal<Generator | null>(null);
  protected rows: Record<string, string>[] = [];
  protected name = '';
  protected tunnelOn = false;
  protected tunnel = { host: '', port: '', name: '' };
  protected hostOn = false;
  protected host = { name: '', address: '', user: '', port: '' };

  // The model as YAML, to change by hand (read when first opened).
  protected templateText = '';
  protected templateLoaded = false;
  protected templateDirty = false;

  // Step 4.
  protected readonly plan = signal<GeneratorPlan | null>(null);
  protected deleteRemoved = false;

  protected readonly params = computed(() => this.draft()?.params ?? []);

  /** Where the parameters stand in the model, to check before going on. */
  protected readonly parts = computed(() => {
    const t = this.draft()?.template;
    if (!t) {
      return [];
    }
    const fields: [string, string][] = [
      ['name', t.name],
      ['description', t.description],
      ['prepare', t.login?.prepare ?? ''],
      ['host', t.remote?.hostId ?? ''],
      ['tunnels', (t.tunnelIds ?? []).join(', ')],
      ['context', t.localKube?.context ?? ''],
      ['gcloud', t.gcloud ?? ''],
    ];
    return fields.filter(([, text]) => !!text).map(([label, text]) => ({ label, parts: split(text) }));
  });

  constructor() {
    queueMicrotask(() => {
      const g = this.generator();
      if (g) {
        this.edit(g);
      } else if (this.environments().length === 0) {
        // Nothing to start from yet: a built-in model.
        this.origin = 'preset';
      } else if (this.environments().length === 1) {
        // Only one to start from: no need to choose it.
        this.sourceId = this.environments()[0].id;
      }
    });
    this.api
      .generatorPresets()
      .then((list) => this.presets.set(list))
      .catch(() => this.presets.set([]));
  }

  private edit(g: Generator): void {
    this.draft.set(g);
    this.name = g.name;
    this.rows = (g.rows ?? []).map((r) => ({ ...(r as Record<string, string>) }));
    this.tunnelOn = !!g.tunnel;
    this.tunnel = { host: g.tunnel?.host ?? '', port: g.tunnel?.port ?? '', name: g.tunnel?.name ?? '' };
    this.hostOn = !!g.host;
    this.host = { name: g.host?.name ?? '', address: g.host?.address ?? '', user: g.host?.user ?? '', port: g.host?.port ?? '' };
    this.templateText = '';
    this.templateLoaded = false;
    this.templateDirty = false;
    this.step.set('rows');
  }

  protected addValue(): void {
    this.values = [...this.values, { name: '', value: '' }];
  }

  protected removeValue(i: number): void {
    this.values = this.values.filter((_, j) => j !== i);
  }

  /** Step 1 → 2, from the model or the environment chosen. */
  protected async start(): Promise<void> {
    if (this.origin === 'preset') {
      this.fromPreset();
    } else if (this.origin === 'file') {
      await this.run(async () => {
        const g = await this.api.generatorFromModel(this.modelText);
        this.edit({ ...g, id: '', links: {} });
        this.startedFrom.set('model');
        this.name = g.name;
      });
    } else {
      await this.fromEnvironment();
    }
  }

  /** A built-in model, as a new generator: its example row to change. */
  private fromPreset(): void {
    const p = this.presets().find((x) => x.id === this.presetId);
    if (!p) {
      this.error.set({ key: 'environments.generator.choosePreset', params: {} } as TranslatableError);
      return;
    }
    this.error.set(null);
    this.edit({ ...structuredClone(p.generator), id: '', links: {} });
    this.startedFrom.set('model');
    this.name = this.presetName(p);
  }

  /** A model's name: a plugin's as written, a built-in one translated. */
  protected presetName(p: GeneratorPreset): string {
    return p.name || this.transloco.translate('environments.generator.preset.' + p.id + '.name');
  }

  protected presetHint(p: GeneratorPreset): string {
    return p.description || this.transloco.translate('environments.generator.preset.' + p.id + '.hint');
  }

  /** A model file chosen on disk: its text goes in the field. */
  protected async readModelFile(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    if (file) {
      this.modelText = await file.text();
    }
    input.value = '';
  }

  /** The model from the environment and its values. */
  private async fromEnvironment(): Promise<void> {
    const given = this.values.map((v) => ({ name: v.name.trim(), value: v.value.trim() })).filter((v) => v.name && v.value);
    if (!this.sourceId || given.length === 0) {
      this.error.set({ key: 'environments.generator.needValues', params: {} } as TranslatableError);
      return;
    }
    await this.run(async () => {
      const g = await this.api.generatorFrom(this.sourceId, given.map((v) => v.name), Object.fromEntries(given.map((v) => [v.name, v.value])));
      this.edit(g);
      this.startedFrom.set('environment');
      this.name = this.transloco.translate('environments.generator.defaultName', { name: g.name });
    });
  }

  protected addRow(): void {
    this.rows = [...this.rows, Object.fromEntries(this.params().map((p) => [p, '']))];
  }

  protected duplicateRow(i: number): void {
    this.rows = [...this.rows.slice(0, i + 1), { ...this.rows[i] }, ...this.rows.slice(i + 1)];
  }

  protected removeRow(i: number): void {
    this.rows = this.rows.filter((_, j) => j !== i);
  }

  /** The environment a row makes, as it will be called. */
  protected rowName(row: Record<string, string>): string {
    return fillParams(this.draft()?.template.name ?? '', row);
  }

  /** The model as YAML, read the first time it is shown. */
  protected async loadTemplate(open: boolean): Promise<void> {
    if (!open || this.templateLoaded) {
      return;
    }
    await this.run(async () => {
      this.templateText = await this.api.generatorTemplateText(this.current());
      this.templateLoaded = true;
    });
  }

  /** Step 2 → 3: a model changed by hand is read first (new {{names}} become columns). */
  protected async toTunnel(): Promise<void> {
    if (!this.templateDirty) {
      this.go('tunnel');
      return;
    }
    await this.run(async () => {
      const g = await this.api.generatorWithTemplate(this.current(), this.templateText);
      this.draft.set(g);
      this.templateDirty = false;
      const missing = (g.params ?? []).filter((p) => this.rows.some((r) => !(p in r)));
      if (missing.length) {
        // New parameters: fill them in the rows before going on.
        this.rows = this.rows.map((r) => ({ ...Object.fromEntries(missing.map((p) => [p, ''])), ...r }));
        return;
      }
      this.step.set('tunnel');
    });
  }

  /** The generator as the steps have it now. */
  private current(): Generator {
    const g = this.draft()!;
    return {
      ...g,
      name: this.name.trim(),
      rows: this.rows.map((r) => ({ ...r })),
      tunnel: this.tunnelOn ? { host: this.tunnel.host.trim(), port: this.tunnel.port.trim(), name: this.tunnel.name.trim() } : null,
      host: this.hostOn
        ? { name: this.host.name.trim(), address: this.host.address.trim(), user: this.host.user.trim(), port: this.host.port.trim() }
        : null,
    };
  }

  protected async preview(): Promise<void> {
    await this.run(async () => {
      this.plan.set(await this.api.planGenerator(this.current()));
      this.deleteRemoved = false;
      this.step.set('preview');
    });
  }

  protected async generate(): Promise<void> {
    await this.run(async () => {
      const g = await this.api.generate(this.current(), this.deleteRemoved);
      this.generated.emit(Object.keys(g.links ?? {}).length);
    });
  }

  protected go(step: Step): void {
    this.error.set(null);
    this.step.set(step);
  }

  private async run(work: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      await work();
    } catch (err) {
      this.error.set(toTranslatableError(err));
    } finally {
      this.busy.set(false);
    }
  }
}

function split(text: string): Part[] {
  const out: Part[] = [];
  let last = 0;
  for (const m of text.matchAll(PARAM)) {
    if (m.index! > last) {
      out.push({ text: text.slice(last, m.index), param: false });
    }
    out.push({ text: m[0], param: true });
    last = m.index! + m[0].length;
  }
  if (last < text.length) {
    out.push({ text: text.slice(last), param: false });
  }
  return out;
}
