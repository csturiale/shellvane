import { TestBed } from '@angular/core/testing';

import { STAR_AFTER_DAYS, StarStore } from './star.store';

describe('StarStore', () => {
  const day = 24 * 60 * 60 * 1000;

  beforeEach(() => {
    localStorage.clear();
    TestBed.configureTestingModule({});
  });

  function usedOn(days: number): StarStore {
    const store = TestBed.inject(StarStore);
    const start = Date.now();
    for (let i = 1; i < days; i++) {
      store.visit(start + i * day);
      store.visit(start + i * day + 1000); // the same day again: not counted
    }
    return store;
  }

  it('asks only after the app was used on a few different days', () => {
    expect(usedOn(STAR_AFTER_DAYS - 1).ask()).toBe(false);
    localStorage.clear();
    TestBed.resetTestingModule();
    expect(usedOn(STAR_AFTER_DAYS).ask()).toBe(true);
  });

  it('puts the question off with Later, and asks twice at most', () => {
    const store = usedOn(STAR_AFTER_DAYS);
    const base = Date.now() + STAR_AFTER_DAYS * day;
    store.later();
    store.visit(base + 10 * day);
    expect(store.ask()).toBe(false);
    store.visit(base + 40 * day);
    expect(store.ask()).toBe(true);
    store.later();
    store.visit(base + 100 * day);
    expect(store.ask()).toBe(false);
  });

  it('never asks again after No thanks', () => {
    const store = usedOn(STAR_AFTER_DAYS);
    store.never();
    expect(store.ask()).toBe(false);
    expect(localStorage.getItem('shellvane.star.state')).toBe('never');
  });
});
