import { Component, computed, input, model, signal } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';

/** A saved host offered by the picker. */
export interface PickableHost {
  name: string;
  hostname: string;
}

/**
 * A host name to type or to pick among the saved hosts: typing filters
 * them by name or address; a name that matches none is a new host.
 */
@Component({
  selector: 'app-host-picker',
  imports: [TranslocoDirective],
  templateUrl: './host-picker.html',
  styleUrl: './host-picker.scss',
})
export class HostPicker {
  readonly hosts = input<PickableHost[]>([]);
  readonly value = model('');
  readonly label = input('');
  readonly placeholder = input('');

  protected readonly open = signal(false);
  protected readonly query = signal<string | null>(null);
  protected readonly active = signal(0);

  /** The saved hosts that match what is typed (all when the field holds a chosen name). */
  protected readonly matches = computed(() => {
    const q = (this.query() ?? '').trim().toLowerCase();
    const list = this.hosts();
    const found = q ? list.filter((h) => h.name.toLowerCase().includes(q) || h.hostname.toLowerCase().includes(q)) : list;
    return found.slice(0, 50);
  });

  protected onInput(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    this.value.set(v);
    this.query.set(v);
    this.active.set(0);
    this.open.set(true);
  }

  protected onFocus(): void {
    this.query.set(null); // all hosts until something is typed
    this.active.set(0);
    this.open.set(true);
  }

  protected onBlur(): void {
    // After a click on a choice, which happens on pointerdown.
    setTimeout(() => this.open.set(false), 150);
  }

  protected choose(h: PickableHost): void {
    this.value.set(h.name);
    this.open.set(false);
  }

  protected onKeydown(ev: KeyboardEvent): void {
    const list = this.matches();
    if (ev.key === 'ArrowDown') {
      ev.preventDefault();
      this.open.set(true);
      this.active.set(Math.min(this.active() + 1, list.length - 1));
    } else if (ev.key === 'ArrowUp') {
      ev.preventDefault();
      this.active.set(Math.max(this.active() - 1, 0));
    } else if (ev.key === 'Enter' && this.open() && list[this.active()]) {
      ev.preventDefault();
      this.choose(list[this.active()]);
    } else if (ev.key === 'Escape' && this.open()) {
      ev.stopPropagation();
      this.open.set(false);
    }
  }
}
