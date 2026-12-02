import { Injectable } from '@angular/core';

import { EnvironmentService } from '../../../../bindings/github.com/csturiale/shellvane/app';
import type { CopiedSecret, LoginCheck } from '../../../../bindings/github.com/csturiale/shellvane/app';
import type { Environment, Generator, GeneratorPlan, GeneratorPreset } from '../../../../bindings/github.com/csturiale/shellvane/core/environments';

export type { CopiedSecret, Environment, Generator, GeneratorPlan, GeneratorPreset, LoginCheck };

/** Environments. Tests replace this class with a fake. */
@Injectable({ providedIn: 'root' })
export class EnvironmentApi {
  async list(): Promise<Environment[]> {
    return (await EnvironmentService.List()) ?? [];
  }
  save(e: Environment): Promise<Environment> {
    return EnvironmentService.Save(e);
  }
  delete(id: string): Promise<void> {
    return EnvironmentService.Delete(id);
  }
  checkLogin(command: string, values: Record<string, string>, gcloud = ''): Promise<LoginCheck> {
    return EnvironmentService.CheckLogin(command, values, gcloud);
  }
  /** Copies the login secret's password to the clipboard (it never reaches the UI). */
  /** cancel() stops it (a sign-in waiting in the browser, the user skips the password). */
  copyLoginSecret(envId: string, values: Record<string, string>, seconds = 0): Promise<CopiedSecret> & { cancel?: () => void } {
    return EnvironmentService.CopyLoginSecret(envId, values, seconds);
  }
  async gcloudProfiles(): Promise<string[]> {
    return (await EnvironmentService.GcloudProfiles()) ?? [];
  }
  export(id: string): Promise<string> {
    return EnvironmentService.Export(id);
  }
  /** Links a configuration to the environments waiting for name. */
  linkPlugin(name: string, configId: string): Promise<number> {
    return EnvironmentService.LinkPlugin(name, configId);
  }
  import(text: string): Promise<Environment> {
    return EnvironmentService.Import(text);
  }
  async generators(): Promise<Generator[]> {
    return (await EnvironmentService.Generators()) ?? [];
  }
  /** A generator from an environment: values (by parameter) become {{parameters}}. */
  generatorFrom(envId: string, params: string[], values: Record<string, string>): Promise<Generator> {
    return EnvironmentService.GeneratorFrom(envId, params, values);
  }
  /** The built-in models: the usual setups, with an example row. */
  async generatorPresets(): Promise<GeneratorPreset[]> {
    return (await EnvironmentService.GeneratorPresets()) ?? [];
  }
  /** A generator's model as YAML. */
  generatorTemplateText(g: Generator): Promise<string> {
    return EnvironmentService.GeneratorTemplateText(g);
  }
  /** g with the model written as YAML; its new {{names}} become parameters. */
  generatorWithTemplate(g: Generator, text: string): Promise<Generator> {
    return EnvironmentService.GeneratorWithTemplate(g, text);
  }
  /** g as a model file (YAML), to share or put in a plugin. */
  generatorModelText(g: Generator): Promise<string> {
    return EnvironmentService.GeneratorModelText(g);
  }
  /** A new generator from a model file. */
  generatorFromModel(text: string): Promise<Generator> {
    return EnvironmentService.GeneratorFromModel(text);
  }
  planGenerator(g: Generator): Promise<GeneratorPlan> {
    return EnvironmentService.PlanGenerator(g);
  }
  generate(g: Generator, deleteRemoved: boolean): Promise<Generator> {
    return EnvironmentService.Generate(g, deleteRemoved);
  }
  deleteGenerator(id: string): Promise<void> {
    return EnvironmentService.DeleteGenerator(id);
  }
}
