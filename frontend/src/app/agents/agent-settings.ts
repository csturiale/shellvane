import { Component, inject, signal } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { LucideCopy } from '@lucide/angular';

import { writeClipboard } from '../core/clipboard';
import { HelpLink } from '../guide/help-link';
import { AgentsStore, MCP_COMMAND } from './agents.store';

/** AI agents section of the settings page. */
@Component({
  selector: 'app-agent-settings',
  imports: [TranslocoDirective, HelpLink, LucideCopy],
  templateUrl: './agent-settings.html',
  styleUrl: './agent-settings.scss',
})
export class AgentSettings {
  protected readonly store = inject(AgentsStore);
  protected readonly command = MCP_COMMAND;
  /** The usual JSON configuration of MCP clients. */
  protected readonly config = JSON.stringify({ mcpServers: { shellvane: { command: 'shellvane-cli', args: ['mcp'] } } });
  protected readonly copied = signal('');

  protected async copy(text: string): Promise<void> {
    try {
      await writeClipboard(text);
      this.copied.set(text);
      setTimeout(() => this.copied.set(''), 2000);
    } catch {
      // The text stays visible to copy by hand.
    }
  }
}
