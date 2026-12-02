import { Component, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { LucideCopy, LucidePlus, LucideTrash2 } from '@lucide/angular';

import { Environment, EnvironmentApi, Generator, GeneratorPlan } from '../core/backend/environment-api';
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
 * Generates environments from one that works: the values that change from
 * one to another become parameters, each row of the grid gives them for
 * one environment, a SOCKS tunnel is made for each, and a preview says what
 * will be created, updated, taken over or deleted.
 */
@Component({
  selector: 'app-generator-dialog',
  imports: [TranslocoDirective, FormsModule, Modal, LucidePlus, LucideCopy, LucideTrash2],
  templateUrl: './generator-dialog.html',
  styleUrl: './generator-dialog.scss',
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

  // Step 1: the environment and its values that change.
  protected sourceId = '';
  protected values: { name: string; value: string }[] = [
    { name: '', value: '' },
    { name: '', value: '' },
  ];

  // The generator being made or changed.
  protected readonly draft = signal<Generator | null>(null);
  protected rows: Record<string, string>[] = [];
  protected name = '';
  protected tunnelOn = false;
  protected tunnel = { host: '', port: '', name: '' };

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
      }
    });
  }

  private edit(g: Generator): void {
    this.draft.set(g);
    this.name = g.name;
    this.rows = (g.rows ?? []).map((r) => ({ ...(r as Record<string, string>) }));
    this.tunnelOn = !!g.tunnel;
    this.tunnel = { host: g.tunnel?.host ?? '', port: g.tunnel?.port ?? '', name: g.tunnel?.name ?? '' };
    this.step.set('rows');
  }

  protected addValue(): void {
    this.values = [...this.values, { name: '', value: '' }];
  }

  protected removeValue(i: number): void {
    this.values = this.values.filter((_, j) => j !== i);
  }

  /** Step 1 → 2: the model from the environment and its values. */
  protected async fromEnvironment(): Promise<void> {
    const given = this.values.map((v) => ({ name: v.name.trim(), value: v.value.trim() })).filter((v) => v.name && v.value);
    if (!this.sourceId || given.length === 0) {
      this.error.set({ key: 'environments.generator.needValues', params: {} } as TranslatableError);
      return;
    }
    await this.run(async () => {
      const g = await this.api.generatorFrom(this.sourceId, given.map((v) => v.name), Object.fromEntries(given.map((v) => [v.name, v.value])));
      this.edit(g);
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

  /** The generator as the steps have it now. */
  private current(): Generator {
    const g = this.draft()!;
    return {
      ...g,
      name: this.name.trim(),
      rows: this.rows.map((r) => ({ ...r })),
      tunnel: this.tunnelOn ? { host: this.tunnel.host.trim(), port: this.tunnel.port.trim(), name: this.tunnel.name.trim() } : null,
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
