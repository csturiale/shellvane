import { Injectable, computed, signal } from '@angular/core';

import { openUrl } from '../browser';
import { readPreference, writePreference } from '../preferences';
import { REPO_URL } from '../site';

/** Days on which the app was opened before the invitation shows. */
export const STAR_AFTER_DAYS = 5;

/** How long "Later" puts the invitation off. */
const LATER_MS = 30 * 24 * 60 * 60 * 1000;

/** How many times the invitation shows at most. */
const MAX_ASKS = 2;

function today(now: number): string {
  return new Date(now).toISOString().slice(0, 10);
}

/**
 * The invitation to star the project on GitHub: shown once the app has been
 * used on a few different days, at most twice, never again after a star or
 * "No thanks". Everything stays on this computer.
 */
@Injectable({ providedIn: 'root' })
export class StarStore {
  private readonly days = signal(Number(readPreference('star.days') ?? '0') || 0);
  private readonly state = signal(readPreference('star.state') ?? ''); // '' | 'done' | 'never'
  private readonly asks = signal(Number(readPreference('star.asks') ?? '0') || 0);
  private readonly laterUntil = signal(Number(readPreference('star.later') ?? '0') || 0);
  private readonly now = signal(Date.now());

  /** Whether the invitation should show now. */
  readonly ask = computed(
    () => this.state() === '' && this.days() >= STAR_AFTER_DAYS && this.asks() < MAX_ASKS && this.now() >= this.laterUntil(),
  );

  constructor() {
    this.visit(Date.now());
  }

  /** Counts the day the app is opened on, once per day. */
  visit(now: number): void {
    this.now.set(now);
    const day = today(now);
    if (readPreference('star.lastDay') === day) {
      return;
    }
    writePreference('star.lastDay', day);
    this.days.update((d) => d + 1);
    writePreference('star.days', String(this.days()));
  }

  /** Opens the repository: the invitation does not show again. */
  star(): void {
    this.setState('done');
    void openUrl(REPO_URL);
  }

  /** Puts the invitation off for a month (it shows twice at most). */
  later(): void {
    this.asks.update((n) => n + 1);
    writePreference('star.asks', String(this.asks()));
    this.laterUntil.set(this.now() + LATER_MS);
    writePreference('star.later', String(this.laterUntil()));
  }

  /** Never shows the invitation again. */
  never(): void {
    this.setState('never');
  }

  private setState(s: string): void {
    this.state.set(s);
    writePreference('star.state', s);
  }
}
