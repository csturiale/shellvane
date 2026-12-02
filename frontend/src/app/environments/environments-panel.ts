import { NgComponentOutlet } from '@angular/common';
import { Sharing } from '../extensions/sharing';
import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslocoDirective, TranslocoService } from '@jsverse/transloco';
import { LucideCopy, LucideLayers, LucidePencil, LucidePlay, LucidePlus, LucideSearch, LucideSquare, LucideSquareTerminal, LucideTrash2, LucideUpload, LucideUserRound, LucideWandSparkles } from '@lucide/angular';

import { Environment, EnvironmentApi, Generator } from '../core/backend/environment-api';
import { GeneratorDialog } from './generator-dialog';
import { PluginApi, Requirement } from '../core/backend/plugin-api';
import { toTranslatableError } from '../core/backend/errors';
import { writeClipboard } from '../core/clipboard';
import { HelpLink } from '../guide/help-link';
import { HostsStore } from '../hosts/hosts.store';
import { TunnelsStore } from '../tunnels/tunnels.store';
import { ConfirmDialog } from '../shared/confirm-dialog';
import { Modal } from '../shared/modal';
import { RememberSelect } from '../shared/remember-select';
import { PersonalValues, Remember } from '../core/personal-values';
import { EnvironmentDialog } from './environment-dialog';
import { EnvironmentsStore, StepId } from './environments.store';

/** Environments: start everything a system needs in one click. */
@Component({
  selector: 'app-environments-panel',
  imports: [NgComponentOutlet, FormsModule, TranslocoDirective, Modal, ConfirmDialog, EnvironmentDialog, HelpLink, LucidePlus, LucidePlay, LucideSquare, LucideSquareTerminal, LucidePencil, LucideTrash2, LucideCopy, LucideUpload, LucideLayers, LucideUserRound, LucideSearch, LucideWandSparkles, RememberSelect, GeneratorDialog],
  templateUrl: './environments-panel.html',
  styleUrls: ['../shared/form.scss', './environments-panel.scss'],
})
export class EnvironmentsPanel {
  protected readonly store = inject(EnvironmentsStore);
  private readonly personalValues = inject(PersonalValues);
  /** Ticks every second while a step runs, for the elapsed time. */
  private readonly now = signal(Date.now());
  private readonly ticker = setInterval(() => {
    if (this.store.runs().some((r) => r.steps.some((s) => s.state === 'running'))) {
      this.now.set(Date.now());
    }
  }, 1000);

  protected elapsed(since: number): number {
    return Math.max(0, Math.round((this.now() - since) / 1000));
  }

  ngOnDestroy(): void {
    clearInterval(this.ticker);
  }
  private readonly hosts = inject(HostsStore);
  private readonly tunnels = inject(TunnelsStore);
  protected readonly transloco = inject(TranslocoService);
  protected readonly sharing = inject(Sharing);
  private readonly pluginApi = inject(PluginApi);
  private readonly envApi = inject(EnvironmentApi);
  /** Plugin names by ID, to name the one a shared environment needs. */
  private readonly pluginNames = signal<Map<string, string>>(new Map());
  /** Saved generators, and the one open in the wizard ('new' for a new one). */
  protected readonly generators = signal<Generator[]>([]);
  protected readonly generating = signal<Generator | 'new' | null>(null);
  protected readonly deletingGenerator = signal<Generator | null>(null);
  /** The plugin configuration being set up for a shared environment. */
  protected readonly settingUp = signal<{ name: string; req: Requirement } | null>(null);
  protected readonly shareFailed = (key: string) => this.message.set(this.transloco.translate(key));
  protected readonly closeReview = () => this.reviewing.set(null);
  /** The reviewed environment's commands are approved: start it. */
  protected readonly approveReview = () => {
    const env = this.reviewing();
    this.reviewing.set(null);
    if (env) {
      this.start(env);
    }
  };
  /** A shared environment whose commands wait for approval. */
  protected readonly reviewing = signal<Environment | null>(null);

  protected readonly editing = signal<Environment | 'new' | null>(null);
  protected readonly deleting = signal<Environment | null>(null);
  /** Values asked before a start, or only this person's values (mine: nothing starts). */
  protected readonly asking = signal<{ env: Environment; from: StepId; mine?: boolean } | null>(null);
  protected readonly importing = signal(false);
  protected readonly message = signal<string | null>(null);
  /** Text typed in the filter: environments whose name or description has it. */
  protected readonly filter = signal('');
  protected readonly shown = computed(() => {
    const q = this.filter().trim().toLowerCase();
    const list = this.store.list();
    return q ? list.filter((e) => `${e.name}\n${e.description ?? ''}`.toLowerCase().includes(q)) : list;
  });
  protected readonly hostNames = computed(() => new Map(this.hosts.hosts().map((h) => [h.id, h.name])));
  protected values: Record<string, string> = {};
  /** Personal values missing in some environments, asked all at once. */
  protected readonly missing = computed(() => this.store.missingPersonal());
  protected readonly fillingMissing = signal(false);
  protected readonly missingNames = computed(() => this.missing().map((m) => m.name).join(', '));
  protected missingValues: Record<string, string> = {};
  /** Where each personal value typed in the dialog is remembered. */
  protected where: Record<string, Remember> = {};
  protected importText = '';
  /** Values used by the last start, for "retry from here". */
  private readonly lastValues = new Map<string, Record<string, string>>();

  constructor() {
    void this.store.load().catch((err) => this.fail(err));
    void this.loadGenerators();
    void this.pluginApi.plugins().then(
      (list) => this.pluginNames.set(new Map(list.map((p) => [p.id, p.name]))),
      () => undefined,
    );
    if (!this.hosts.loaded()) {
      void this.hosts.load().catch(() => undefined);
    }
  }

  /** Starts, asking for the variables first when there are any. */
  /** The hosts, tunnels, layout or plugin the environment names and this computer lacks. */
  protected absentRefs(env: Environment): string {
    return (env.missing ?? []).map((m) => m.name).join(', ');
  }

  private async loadGenerators(): Promise<void> {
    this.generators.set(await this.envApi.generators().catch(() => []));
  }

  /** Copies a generator as a model file, to share or put in a plugin. */
  protected async copyModel(g: Generator): Promise<void> {
    try {
      await writeClipboard(await this.envApi.generatorModelText(g));
      this.message.set(this.transloco.translate('environments.generator.modelCopied', { name: g.name }));
    } catch (err) {
      this.fail(err);
    }
  }

  /** The wizard made or updated n environments. */
  protected async onGenerated(n: number): Promise<void> {
    this.generating.set(null);
    // It may have saved jump hosts and tunnels too.
    await Promise.all([this.store.load(), this.loadGenerators(), this.hosts.load(), this.tunnels.load()]);
    this.message.set(this.transloco.translate('environments.generator.done', { n }));
  }

  protected async confirmDeleteGenerator(): Promise<void> {
    const g = this.deletingGenerator();
    this.deletingGenerator.set(null);
    if (g) {
      await this.envApi.deleteGenerator(g.id).catch((err) => this.fail(err));
      await this.loadGenerators();
    }
  }

  /** Plugin configurations the environment needs and says how to set up. */
  protected pluginNeeds(env: Environment): { name: string; req: Requirement }[] {
    return (env.missing ?? []).flatMap((m) => (m.kind === 'plugin' && m.plugin ? [{ name: m.name, req: m.plugin }] : []));
  }

  protected pluginName(id: string): string {
    return this.pluginNames().get(id) ?? id;
  }

  /** The shared settings, shown before anything is set up. */
  protected requirementText(req: Requirement): string {
    const lines = Object.entries(req.settings ?? {}).map(([k, v]) => `${k} = ${v}`);
    return lines.length ? lines.join('\n') : this.transloco.translate('environments.setUpPluginNoSettings');
  }

  /** Sets up the configuration (after the user saw its settings) and links
   * it to every environment waiting for it. */
  protected async setUpPlugin(): Promise<void> {
    const s = this.settingUp();
    this.settingUp.set(null);
    if (!s) {
      return;
    }
    try {
      const cfg = await this.pluginApi.setUpRequirement(s.req);
      await this.envApi.linkPlugin(s.name, cfg.id);
      await this.store.load();
      this.message.set(this.transloco.translate('environments.pluginSetUp', { plugin: this.pluginName(s.req.plugin), name: cfg.name }));
    } catch (err) {
      this.fail(err);
    }
  }

  /** Goes to the running environment's terminal used last, or opens one when none is left. */
  protected showTerminal(env: Environment): void {
    if (!this.store.showTerminal(env.id) && this.store.isUp(env.id)) {
      void this.store.openTerminal(env.id);
    }
  }

  protected start(env: Environment, from: StepId = 'login'): void {
    if (this.sharing.needsReview('environment', env.id)) {
      this.reviewing.set(env); // its commands changed in the team: approve them first
      return;
    }
    // Personal values already known are not asked again.
    if (from === 'login' && this.store.needsValues(env)) {
      this.askValues(env, from);
      return;
    }
    this.run(env, from === 'login' ? {} : (this.lastValues.get(env.id) ?? {}), from);
  }

  /** This person's values of the personal variables, to see or change. */
  protected editMine(env: Environment): void {
    this.askValues(env, 'login', true);
  }

  protected personal(env: Environment): boolean {
    return (env.variables ?? []).some((v) => v.personal);
  }

  private askValues(env: Environment, from: StepId, mine = false): void {
    const last = { ...(this.lastValues.get(env.id) ?? {}), ...this.store.personalValues(env) };
    this.values = Object.fromEntries((env.variables ?? []).map((v) => [v.name, last[v.name] ?? v.default ?? '']));
    const sources = this.store.personalSources(env);
    this.where = Object.fromEntries(Object.entries(sources).map(([n, src]) => [n, src === 'here' ? 'here' : 'global']));
    this.asking.set({ env, from, mine });
  }

  protected fillMissing(): void {
    this.missingValues = Object.fromEntries(this.missing().map((m) => [m.name, '']));
    this.fillingMissing.set(true);
  }

  /** Remembers the values typed, everywhere (every environment that uses the name). */
  protected saveMissing(): void {
    for (const [name, value] of Object.entries(this.missingValues)) {
      if (value.trim()) {
        this.personalValues.setGlobal(name, value.trim());
      }
    }
    this.fillingMissing.set(false);
  }

  protected confirmValues(): void {
    const a = this.asking();
    this.asking.set(null);
    if (!a) {
      return;
    }
    this.store.setPersonalValues(a.env, this.values, this.where);
    if (!a.mine) {
      this.run(a.env, { ...this.values }, a.from);
    }
  }

  private run(env: Environment, values: Record<string, string>, from: StepId): void {
    this.lastValues.set(env.id, values);
    this.message.set(null);
    void this.store.start(env, values, from);
  }

  protected async exportEnv(env: Environment): Promise<void> {
    try {
      await writeClipboard(await this.store.export(env.id));
      this.message.set(this.transloco.translate('environments.exported', { name: env.name }));
    } catch (err) {
      this.fail(err);
    }
  }

  protected async doImport(): Promise<void> {
    try {
      await this.store.import(this.importText);
      this.importing.set(false);
      this.importText = '';
    } catch (err) {
      this.fail(err);
    }
  }

  protected async confirmDelete(): Promise<void> {
    const e = this.deleting();
    this.deleting.set(null);
    if (e) {
      await this.store.delete(e.id).catch((err) => this.fail(err));
    }
  }

  private fail(err: unknown): void {
    const e = toTranslatableError(err);
    this.message.set(this.transloco.translate(e.key, e.params));
  }
}
