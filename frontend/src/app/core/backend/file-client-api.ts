import { Injectable } from '@angular/core';
import { Events } from '@wailsio/runtime';

import { FileClientService } from '../../../../bindings/github.com/csturiale/shellvane/app';
import type { FileClientRequest } from '../../../../bindings/github.com/csturiale/shellvane/app';
import { FileclientClosed, FileclientRequest } from '../../../../bindings/events';

export type { FileClientRequest };

/** Other apps asking to open hosts' files. Tests replace this class with a fake. */
@Injectable({ providedIn: 'root' })
export class FileClientApi {
  async pending(): Promise<FileClientRequest[]> {
    return (await FileClientService.Pending()) ?? [];
  }
  answer(id: string, allow: boolean): Promise<void> {
    return FileClientService.Answer(id, allow);
  }
  onRequest(handler: (r: FileClientRequest) => void): () => void {
    return Events.On(FileclientRequest, (ev) => handler(ev.data));
  }
  onClosed(handler: (id: string) => void): () => void {
    return Events.On(FileclientClosed, (ev) => handler(ev.data));
  }
}
