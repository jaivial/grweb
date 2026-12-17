import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { GrButton, GrIcon, GrInput } from '@grcup/ui';
import { Outside } from '../../layout/outside';
import { BoHoja } from '../../shared/ui';
import type { SorteoItem } from './sorteo-api';

const focus = 'focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_rgb(230_96_107/0.9)]';

/** «N participantes · M ganadores» */
const detalle = (s: SorteoItem): string =>
  `${s.totalParticipantes} ${s.totalParticipantes === 1 ? 'participante' : 'participantes'} · ${s.totalGanadores} ${s.totalGanadores === 1 ? 'ganador' : 'ganadores'}`;

/**
 * Sorteo (workspace) selector, in the style of the shell's workspace switcher: on desktop a dropdown under the
 * control, on phones and tablets (< 1280 px) a bottom sheet. «Nuevo sorteo» creates one and selects it.
 */
@Component({
  selector: 'bo-sorteo-selector',
  imports: [FormsModule, NgTemplateOutlet, BoHoja, Outside, GrButton, GrIcon, GrInput],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'relative block' },
  template: `
    @let actual = seleccionado();
    <div (boOutside)="cerrar()">
    <button type="button" (click)="alternar()" [attr.aria-expanded]="abierto()" aria-haspopup="listbox" aria-label="Sorteo"
      class="flex h-13 w-full items-center gap-2 rounded-md border bg-bg-card px-2 text-left transition-colors hover:border-line-hover motion-reduce:transition-none sm:w-[320px] ${focus}"
      [class.border-accent]="abierto()" [class.border-line-subtle]="!abierto()">
      <span class="flex size-8 shrink-0 items-center justify-center rounded-sm bg-accent/16 text-accent-text"><gr-icon name="ticket" [size]="16" /></span>
      <span class="flex min-w-0 flex-1 flex-col gap-1">
        <span class="truncate text-[14px] leading-[17px] font-semibold text-text-primary">{{ actual?.nombre ?? 'Sorteo' }}</span>
        <span class="truncate text-body-xs text-text-tertiary">{{ actual ? detalle(actual) : 'Cargando sorteos…' }}</span>
      </span>
      <gr-icon name="chevrons-up-down" [size]="14" class="shrink-0 text-text-tertiary" />
    </button>

    @if (abierto() && !hoja()) {
      <div class="absolute top-full left-0 z-40 mt-2 flex w-[320px] flex-col rounded-md border border-line-strong bg-bg-raised p-1 shadow-card" role="listbox" aria-label="Sorteos">
        <ng-container *ngTemplateOutlet="opciones; context: { $implicit: false }" />
      </div>
    }
    <div>
      <bo-hoja [abierto]="abierto() && hoja()" titulo="Sorteo" (cerrar)="cerrar()">
        <ng-container *ngTemplateOutlet="opciones; context: { $implicit: true }" />
      </bo-hoja>
    </div>

    <ng-template #opciones let-hoja>
      <div class="flex flex-col" [class.gap-1]="hoja" [class.px-1]="hoja">
        @for (s of items(); track s.id) {
          <button type="button" role="option" [attr.aria-selected]="s.id === current()" (click)="elegir(s.id)"
            class="flex items-center gap-2 rounded-sm p-2 text-left hover:bg-bg-hover ${focus}" [class.bg-accent/12]="s.id === current()"
            [class.min-h-[52px]]="hoja">
            <span class="flex min-w-0 flex-1 flex-col gap-1">
              <span class="truncate text-[14px] leading-[17px] font-semibold text-text-primary">{{ s.nombre }}</span>
              <span class="truncate text-body-xs text-text-tertiary">{{ detalle(s) }}</span>
            </span>
            @if (s.id === current()) { <gr-icon name="check" [size]="16" class="text-accent-text" /> }
          </button>
        }
        @if (!items().length) { <p class="px-2 py-3 text-body-s text-text-tertiary">Todavía no hay sorteos.</p> }
        @if (puedeCrear()) {
          <span class="my-1 h-px bg-line-subtle"></span>
          <form class="flex items-center gap-2 p-1" (ngSubmit)="crear()">
            <input grInput name="nuevo" autocomplete="off" maxlength="60" placeholder="Nombre del nuevo sorteo" class="min-w-0 flex-1"
              [ngModel]="nombre()" (ngModelChange)="nombre.set($event)" [disabled]="creando()" />
            <button type="submit" grButton variant="secondary" icon="plus" [loading]="creando()" [disabled]="!nombre().trim()">Crear</button>
          </form>
        }
      </div>
    </ng-template>
    </div>
  `,
})
export class SorteoSelector {
  readonly items = input<SorteoItem[]>([]);
  readonly current = input('');
  readonly puedeCrear = input(false);
  readonly pick = output<string>();
  readonly nuevo = output<string>();
  protected readonly abierto = signal(false);
  /** Phones and tablets (< 1280 px): bottom sheet; desktop: dropdown. Decided when it opens. */
  protected readonly hoja = signal(false);
  protected readonly nombre = signal('');
  protected readonly creando = signal(false);
  protected readonly seleccionado = computed(() => this.items().find((s) => s.id === this.current()) ?? null);
  protected readonly detalle = detalle;

  protected alternar(): void {
    if (this.abierto()) return this.cerrar();
    this.hoja.set(typeof matchMedia === 'function' && !matchMedia('(min-width: 1280px)').matches);
    this.abierto.set(true);
  }

  protected cerrar(): void {
    this.abierto.set(false);
  }

  protected elegir(id: string): void {
    this.cerrar();
    if (id !== this.current()) this.pick.emit(id);
  }

  protected crear(): void {
    const nombre = this.nombre().trim();
    if (!nombre || this.creando()) return;
    this.creando.set(true);
    this.nuevo.emit(nombre);
  }

  /** Called by the parent once the sorteo exists (or the request failed). */
  finCrear(): void {
    this.creando.set(false);
    this.nombre.set('');
    this.cerrar();
  }
}
