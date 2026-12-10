import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { COMPETITION_SLUG, FalloApi } from './competition';

/** One athlete of /comparador (athletes service: public profile + «mostrar marcas» + SQ/BP/DL filled in). */
export interface AtletaComparable {
  slug: string;
  nombre: string;
  apellidos: string;
  iniciales: string;
  club: string;
  ciudad: string;
  sexo: 'F' | 'M';
  categoria: string;
  nivel: '' | 'aep2' | 'aep3';
  /** Empty without photo or image authorisation → initials. */
  fotoUrl: string;
  focalX: number;
  focalY: number;
  sq: number;
  bp: number;
  dl: number;
  total: number;
  gl?: number;
}
export interface ListaComparador {
  total: number;
  pagina: number;
  paginas: number;
  atletas: AtletaComparable[];
}
export type Lado = 'a' | 'b';
export type Ganador = Lado | 'empate' | '';
export interface ParComparador {
  a: AtletaComparable;
  b: AtletaComparable;
  ganador: Record<'sq' | 'bp' | 'dl' | 'total' | 'gl', Ganador>;
}
export interface CategoriaComparador {
  sexo: 'F' | 'M';
  categoria: string;
  atletas: number;
}
export interface FiltrosComparador {
  q?: string;
  nivel?: '' | 'aep2' | 'aep3';
  sexo?: '' | 'F' | 'M';
  categoria?: string;
  pagina?: number;
  tam?: number;
}

/** AEP/IPF weight classes per sex (the weight filter depends on the sex filter). */
export const CATEGORIAS_PESO: Record<'F' | 'M', string[]> = {
  M: ['-59', '-66', '-74', '-83', '-93', '-105', '-120', '+120'],
  F: ['-47', '-52', '-57', '-63', '-69', '-76', '-84', '+84'],
};

const base = `/api/competiciones/${COMPETITION_SLUG}/comparador`;

/** Comparador API. `fresca` skips the 15 s HTTP cache after a live «atletas.comparador» event. */
@Injectable({ providedIn: 'root' })
export class ComparadorApi {
  private readonly http = inject(HttpClient);
  /** Upstream failure → 503 on the server render (never a false «no hay atletas»). */
  private readonly fallo = inject(FalloApi);

  private async pedir<T>(req: Promise<T>): Promise<T> {
    try {
      return await req;
    } catch (e) {
      this.fallo.marcar(e);
      throw e;
    }
  }

  lista(f: FiltrosComparador, fresca = false): Promise<ListaComparador> {
    const params: Record<string, string> = {};
    for (const [k, v] of Object.entries(f)) if (v !== undefined && v !== '' && v !== null) params[k] = String(v);
    if (fresca) params['v'] = String(Date.now());
    return this.pedir(firstValueFrom(this.http.get<ListaComparador>(base + '/atletas', { params })));
  }

  par(a: string, b: string, fresca = false): Promise<ParComparador> {
    const params: Record<string, string> = {};
    if (a) params['a'] = a;
    if (b) params['b'] = b;
    if (fresca) params['v'] = String(Date.now());
    return this.pedir(firstValueFrom(this.http.get<ParComparador>(base, { params })));
  }
}
