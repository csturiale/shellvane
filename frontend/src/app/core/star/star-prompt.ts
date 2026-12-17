import { Component, inject } from '@angular/core';
import { TranslocoDirective } from '@jsverse/transloco';
import { LucideStar, LucideX } from '@lucide/angular';

import { StarStore } from './star.store';

/** A small notice inviting to star the project on GitHub (see StarStore). */
@Component({
  selector: 'app-star-prompt',
  imports: [TranslocoDirective, LucideStar, LucideX],
  templateUrl: './star-prompt.html',
  styleUrl: './star-prompt.scss',
})
export class StarPrompt {
  protected readonly store = inject(StarStore);
}
