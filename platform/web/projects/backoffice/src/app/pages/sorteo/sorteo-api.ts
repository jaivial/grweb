import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';

/** One draw (workspace) of the in-person raffle: its own participants and its own winners. */
export interface SorteoItem {
  id: string;
  nombre: string;
  orden: number;
  createdAt: string;
  totalParticipantes: number;
  totalGanadores: number;
  items?: { id: string; nombre: string }[];
}

/** One person with a cash ticket in the in-person draw (raffle …/sorteo/participantes). */
export interface ParticipanteSorteo {
  id: string;
  nombre: string;
  createdAt: string;
}

/** One draw of the in-person raffle (raffle …/sorteo/realizar and …/sorteo/historial). */
export interface ResultadoSorteo {
  id: string;
  sorteoId: string;
  sorteoNombre?: string;
  premios?: { id: string; nombre: string; nota?: string }[];
  participanteId: string;
  participanteNombre: string;
  total: number;
  actor: string;
  createdAt: string;
}

export interface ListaParticipantes {
  items: ParticipanteSorteo[];
  total: number;
}

/** What injecting the range [inicio, fin] would do: the ticket numbers that already exist in the sorteo. */
export interface PrevioInyeccion {
  inicio: number;
  fin: number;
  total: number;
  existentes: number[];
  nuevos: number[];
}

/** The list after injecting, plus how many ticket numbers were added and how many already existed. */
export interface ResultadoInyeccion extends ListaParticipantes {
  insertados: number;
  omitidos: number;
}

/** Sorteo presencial API (raffle service): sorteos (workspaces), participants and server-side uniform draw. */
@Injectable({ providedIn: 'root' })
export class SorteoApi {
  private readonly http = inject(HttpClient);

  private b(cid: string): string {
    return `/api/admin/competiciones/${cid}/sorteo`;
  }

  /** Show or hide the winners of every sorteo on the web (home + /sorteo): they follow the public stream. */
  async ganadoresVisible(cid: string, visible: boolean): Promise<void> {
    await firstValueFrom(this.http.put(`${this.b(cid)}/ganadores/visible`, { visible }));
  }

  /** Quits one winner from the draw history (the row is removed for good). */
  async borrarGanador(cid: string, id: string): Promise<void> {
    await firstValueFrom(this.http.delete(`${this.b(cid)}/ganadores/${id}`));
  }

  async sorteos(cid: string): Promise<SorteoItem[]> {
    return (await firstValueFrom(this.http.get<{ items: SorteoItem[] | null }>(`${this.b(cid)}/sorteos`))).items ?? [];
  }

  crearSorteo(cid: string, nombre: string): Promise<SorteoItem> {
    return firstValueFrom(this.http.post<SorteoItem>(`${this.b(cid)}/sorteos`, { nombre }));
  }

  async participantes(cid: string, sid: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.get<ListaParticipantes>(`${this.b(cid)}/participantes`, { params: { sorteoId: sid } }))).items ?? [];
  }

  muestra(cid: string, sid: string, limite: number): Promise<ListaParticipantes> {
    return firstValueFrom(this.http.get<ListaParticipantes>(`${this.b(cid)}/participantes`, { params: { sorteoId: sid, limite } }));
  }

  async anadirParticipante(cid: string, sid: string, nombre: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.post<ListaParticipantes>(`${this.b(cid)}/participantes`, { nombre }, { params: { sorteoId: sid } }))).items ?? [];
  }

  async borrarParticipante(cid: string, sid: string, id: string): Promise<ParticipanteSorteo[]> {
    return (await firstValueFrom(this.http.delete<ListaParticipantes>(`${this.b(cid)}/participantes/${id}`, { params: { sorteoId: sid } }))).items ?? this.participantes(cid, sid);
  }

  previaInyeccion(cid: string, sid: string, inicio: number, fin: number): Promise<PrevioInyeccion> {
    return firstValueFrom(this.http.post<PrevioInyeccion>(`${this.b(cid)}/participantes/inyectar/previa`, { inicio, fin }, { params: { sorteoId: sid } }));
  }

  inyectar(cid: string, sid: string, inicio: number, fin: number): Promise<ResultadoInyeccion> {
    return firstValueFrom(this.http.post<ResultadoInyeccion>(`${this.b(cid)}/participantes/inyectar`, { inicio, fin }, { params: { sorteoId: sid } }));
  }

  realizarSorteo(cid: string, sid: string, itemId?: string): Promise<ResultadoSorteo> {
    return firstValueFrom(this.http.post<ResultadoSorteo>(`${this.b(cid)}/realizar`, {}, { params: itemId ? { sorteoId: sid, itemId } : { sorteoId: sid } }));
  }

  guardarPremios(cid: string, sid: string, id: string, items: string[], nota?: string): Promise<void> {
    return firstValueFrom(this.http.put<void>(`${this.b(cid)}/sorteos/${sid}/ganadores/${id}/premios`, { items, nota }));
  }

  async historial(cid: string, sid?: string, completo = false): Promise<ResultadoSorteo[]> {
    const params: Record<string, string | boolean> = { ...(sid ? { sorteoId: sid } : {}), ...(completo ? { completo } : {}) };
    return (await firstValueFrom(this.http.get<{ items: ResultadoSorteo[] | null }>(`${this.b(cid)}/historial`, { params }))).items ?? [];
  }

  /** Lig (o reemplaza) los items de un sorteo: su ganador se asigna automáticamente al sortear. */
  async ligarItems(cid: string, sid: string, items: string[]): Promise<SorteoItem[]> {
    return (await firstValueFrom(this.http.put<{ items: SorteoItem[] | null }>(`${this.b(cid)}/sorteos/${sid}/items`, { items }))).items ?? [];
  }

  /** Elimina el sorteo (workspace): participantes, resultados y la vinculación de sus items (los items se conservan). */
  async borrarSorteo(cid: string, sid: string): Promise<void> {
    await firstValueFrom(this.http.delete(`${this.b(cid)}/sorteos/${sid}`));
  }
}
