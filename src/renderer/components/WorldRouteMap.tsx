import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, CurrentNodeHealth, NetworkOverview } from '../../shared/ipc';
import { FLAG_REGION_LABELS, FlagIcon, resolveNodeFlagCode, type FlagRegionCode } from './FlagIcon';
import type { RoutePhase } from './HomeNetworkOverview';

const MAP_WIDTH = 640;
const MAP_HEIGHT = 280;
const MIN_VIEW_WIDTH = 210;
const VIEWBOX_TRANSITION_MS = 520;
const LON_MIN = -26;
const LAT_MAX = 76;
const LAT_MIN = -56;

export type MapViewBox = { x: number; y: number; w: number; h: number };
export const GLOBAL_VIEW_BOX: MapViewBox = { x: 0, y: 0, w: MAP_WIDTH, h: MAP_HEIGHT };

// Simplified Natural Earth 110m landmass vector paths (public domain), Pacific-centered Miller projection on 640x280.
const WORLD_LAND_PATH =
  'M566 275l2 1 3 1-1 1h-2l-1-1v1l-2 1h-2l-5-3-2-1-3-3 7 3 1-1v-1l2-1h1l1 1zM582 268l2 1-1 1-2 1-1-1-2 1-1-1 3-1h1zM171 265h-3l1-2 3 1zM305 246h1 4v2l-1 1v2-1l-2 2v-1h-1l-2-6zM354 246v1l1-1 1 1v1l-3 3 1 1h-1l-2 1v1l-1 3h-2l-1 1-4-1-1-1 1-1 6-5 4-5zM357 236l1 2v-1h1v2l1 1 4-1-1 2v1h-2l-2 5h-1-1l1-2-1-1-2-1v-1l2-1v-1-1l-4-6h1l1 1h1zM343 209v1l-1-1-2-1-2-3 4 3zM363 200l1 1v1h-1-1l-1-1 1-1 1 1zM135 194l1 3-1 1v-1 2 1l-5 14-1 1-2 1-1-1-1-1-2-4v-1-1l1-1 1-3-1-4 1-1v-1h4l1-1 1-2 1-1h-1 1l2-3v1h1zM301 194l1 1h1 1l1 1 1 7 5 3 1 4 1-1 1 1v2l4 3v1l1 2-1 1 1 1-1 6v1l-1 2-1 1-3 5v4h-1-2l-4 3-1-1h-1v-1h-1l-1 1-6-1-1-1v-2l-1-1-1-1h-1v-1-1l-1 1h-2l2-3v-1l-1 1-1 1-1 2-1-1v-1l-1-2-1-1-5-2-10 1-1 1-2 1v1l-1 1h-7l-3 2h-1-1l-2-1-1-1v-1h1v-1-3l-1-4-3-6v-1h1v1l-1-4 1-5v2l1-1 4-3 7-1 3-3v-1-1l1-1 1 1v-1-1l1 1v-2l3-2 2-1 1 1 1 1h2 1l-1-1 2-3 4-1v-1l-1-1h1l5 2h2 1l-2 2-1 3 8 5 2-1v-1l1-1v-2-5l2-3 2 5zM261 188h-1l-2-2h1l1 1h1zM267 187l-1 1v-1l1-1 1-1h1l4-1-4 2zM256 184h2v1h-4v-1h1zM265 184l-1 1h-2-3v-1h2l1 1 1-1zM239 181l4 1v-1l3 1 1 1h3l2 1-2 1-11-2-5-1 1-2zM323 182l-1-1-1-1v-1l3 2zM316 179l-3 2-3-1v-1h2 1v-1 1h1 1l1-1v-1h1v1zM278 175l1 1h-2-3v-1l2-1zM318 177v1-1l-1-1-3-2h1 1zM285 172v2l2 1 2-1 2-1h1l11 3 1 1 1 1 1 1 3 1v1h-1v2l1 1 2 2h1l2 2-5-1-3-3-2-1h-2l-1 1v1l-1 1h-1-2l-2-2h-1-1-2l1-1 1-1-1-1-1-2-3-1-1-1-3-1-1 1-1-1v-1h-1l2-1h1v-1h-3v-1h-2l-1-1h3l1-1 2 1zM269 167l-2 2h-1-6v1l1 2 1-1h3l-1 1-2 1 2 2v1l1 2v1h-1v-2l-1 1h-1v-1l-1-1v-2l-1 1v2 2l-1 1-1-1 1-2v-1h-1l-1-2 3-5 1-2 6 1zM275 168v1h-1v1 1l-1-1v-2-2h1v1h1zM234 180h-2l-1-2-2-1-6-8-1-1v-2l-6-5v-1h1 3l5 6h2l1 1 1 2h2l-1 2h1 1v2l1 1h1l1 1-1 2zM256 166l2 2h-2l-1 1v2l-2 1v2 3l-1-1-2 1v-1h-2v-1l-3 1v-1h-1-2v-3h-1l-1-2v-1-2l1-1 1 1 2-1v-1l1-1h2l7-7 1 1v1h2l1 1v1h-1v1h-1l-1 2zM271 155v1 1 1l-1-1-1 1 1 1-1 1-2-1v-2l-1-1-3 1 1-2h1l1-1v1h2v-1h1v-2l2 1v1zM191 159h-2l-1-1v-3l1-3 1 1 1 1 1 2-1 2zM267 151l-2 3-1-2 1-2h1l-1 1 2-1zM257 153l-2 2 4-6v2l-1 1zM263 149h1 1v1l-1 1h-1v-1zM269 148l1 2h-2l1 1-1 1-1-3h1l-1-2h2zM262 146v2l-1-1-1-1zM262 137h1 1v2 2h-1l-1 2 1 1h1l3 1v2l-2-1h-1l-1-1h-1-1v-1-1 1l-1-1-1-1v-2l1 1v-3l1-1zM570 137l-3 1v-1h1 1zM550 138h-1-1l-1-1h1 2l1 1zM557 134l5 1 3 1-1 1h-3-1l-1 1-1-1h-3-1v-1h4-1v-1h-1v-1zM242 136l-1 1h-2v-2l1-1h2 1 1l-1 1zM410 136h-1v-3l2 2h-1zM545 129h2l3 3h1 1v1h1 1v1h-6l1-1h-1-1v-1l-1-1-6-2h1-2l-2 1-1 1-1-1 3-2h5zM548 127l-1-2v-1h1v2zM262 129l-1 1-1-1v-2l1-2 1-1 1 1v1zM286 107v1l-1 1-1-1-1 1v1l-1-1v-1l1-1h1zM108 104l-2 1h1l-2 1h-1v-1h2zM88 104l1 1h4l-3 1v-1h-2zM74 99l-1 3-5-2 1-1h2 1zM63 93l1 1-1 3h-1-1v-3-1h1zM297 101l-1 2v1 1l-3 1h-3l-2 2h-2v-2l-7 2 2 1-1 3-1 1-1-1v-1l-1-1-1-1 2-1 4-4h4 1l2-3 1 1 3-2 1-1 1-3v-2l1-1 2-1 1 3-1 2-1 2zM63 91v1h-1l-1-2h1l1-1zM302 86l1 1 2-1v2l-3 1-1 2-3-1-1 2h-2v-2l1-2h2v-3l1-2 2 3zM573 81h1 2l-1 1h-1-2v-1-1zM576 75h-1-2l-1-1v-1l2 1zM467 77h-1l-3-1-3-2-1-1-1-1 5 1v1l1 1 2 1zM586 72l-1 2 1-1 2 1h-1l4 1v2l1-1v2l1 1-1 2h-1-1v-2-1l-2 2h-1l1-1h-2-2-3v-1l1-1h-1l1-2 2-3 1-2h2 1-1zM450 64h2l-1 2 2 2h-1l-2-3-1-1zM302 72l1 4-2-1-1 3 1 3v1l-1-1-1 1-1-6 1-2v-3l-1-2v-3l2-1-1-2h1v2l1 2v2zM34 68l-3 2-3-1 2-2-1-3 2-2 2-1h1l2 2-1 1v2zM69 60l-1 2-2-1v-1l2-1zM414 56l-2 1-1-2h2l1-1h1l1 1zM41 52l-2 3h2 2l-1 2-1 2h2l1 3 1 1 2 3v1h2v2h-1l1 1-2 2h-2-3-1l-1 1h-2-1-1l3-2 1-1h-3v-1l2-1-1-1v-2h3v-1l-1-2h-2l-1-1 1-1h-1l-1 1v-3l-1-1 1-2 1-3 2 1zM392 49l-1 1-1-1-1-1h1 2zM545 43v2l-1-1-1-1 1-1zM541 42l-2 1h-2v-1l1-1h3zM381 39l5 1-1 1-2-1h-2zM535 33v2l1-1 5 3v1h2l1 1-2 1-3-1-1-1-1 1-3 2v-2h-3l2-1v-2l1-3zM20 31v2l2 2-2 2-5 2h-2-2l-5-1 2-1-4-2h3v-1l-4-1 1-1 3-1 3 2 2-2 3 1 2-1zM551 29h-2v-1l1-2 1-1 2 1v2zM366 23l5 3 4 3v2h1v-2l5 1 3 2-2 2h-2l-1 3h-2l-1-1-3-1v-1h-2-2l-1-1 1-1-3 1 1 1-1 1-2 1h-2l3 5v1 1l-3-1-5 2h-2l-3 2-2 2-1 1-3-2-4 2-1-1-2 2-2-1-1 2-2 2v1l2 1v4h-2v2 1l-3 1v3h-3v3l-3 2-2-10v-4l2-1v-2h3l3-3 3-3 3-2 2-4h-3l-1 2-4 3-2-3-4 1-5 5 2 1-4 1h-3v-2h-2l-3 1h-5-6l-6 5-7 6 3 1 1 1 2 1 1-2 2 1 3 2v2l-2 3v2l-1 4-2 3-1 2-6 6-2 1h-1l-2-1-4 3v1 1l-4 3v1l1 1 2 2v2 2 1l-5 2v-2-1l-1-2h2l-1-2-1-1-1 1-1-1v-1h1v-2h-1l-1-1-6 2h1v-1l1-2-1-1-4 4h-2l-1 1 1 1 2 1 1 1 2-1h2 1v1l-2 1-4 4 2 1 3 5v1l-1 1v1h1v2 2h-1l-5 6-2 2-3 2h-2l-1 1v-1l-1 1-3 1h-2v2h-1l-1-1 1-1h-3-1l-2 2-2 1v2l1 2 2 2 2 1 1 1 1 4-1 3-7 5v-1-1l-1-1h-2l-1-1v-2l-2-1h-2l1-1h-2l-1 7h1v2l1 1 4 4 1 1v4l2 2h-2l-1-1-3-1-2-5 1-1-1-1-3-3v1-1l1-6-3-10-1 1-2 2h-1l-1-1v-2-2l-1-2v-1h-1l-2-1-1-4h-2v2l-3-1v1h-1-2v2l-1 1-3 1-5 4v1l-3 1-1 2 1 2v2l-1 1v3h-1l-1 2h1l-2 1v1h-1l-2-1-3-7v-2-1l-2-3-2-10-2 1h-1l-3-2 1-1-3-2h-1v-2l-2-1h-8l-8-1v-2h-1-2l-2 1-2-1-1-1-2-1-1-2-2-2h-1-1-1v1 2l1 2 2 1v1 1l2 2-1-1 1-1h1v1 1 1h4l4-4v3l1 1 4 1 2 3-3 3h-1v3h-1-1v1l-1 1h-1-1v1l-5 1v1 1l-2 1h-3l-1 2-6 1-1 1h-2l-2-4v-3l-3-5-3-3v-2-1l-1-2-1-1h-1l-4-7h-1v-3l-1 4-3-5 3 7 3 5h-1v1l2 2h1l1 6 1 1 1 1 1 2v1l7 7-1 1 3 2h1l11-3v3l-3 7-1 2-2 2-13 12-2 4-1 2v1l1 1v3l2 4 1 7-1 1-1 1-4 3-5 4v1l1 3v4l-5 3v1h1l-1 4-4 5-2 2-2 1-4 3-6-1-5 2-2-2v-1l-1-1h1v-2l-6-9-1-9-5-7v-4l1-4 2-3 1-1v-2l-2-2v-1h1l-3-7-5-7 2-7-1-1-2-2-4 1-3-4-4 1-7 2-5-1-6 2-9-6v-1-1l-3-4-3-2v-3l-1-1-1-1h1l1-1v-3-5-1l-1-1v-1-1h1v-1-1l1-1 1-1 2-4h1l1-2 1-1h1l4-4v-2-2l1-1 4-3 1-2 1-1h1l1 1h4l7-3h7l1-1h4 2 1v1l2-1v1l-1 1 1 1-1 2-1 1 1 1h1v1h1l6 2 1 1 6 3 1-1 1-1-1-1 1-1 1-1h2 2l1 1h3v1h2l5 1 3-1h2v1h2 1 1l1-1 2-6v-1-1-1l1-1h-2-1l-1 1h-3l-1-1h-2l-1 1h-1l-2-1h-2l-1-2-1-1 1-2-1-1 2-2h2l1-1h4l2-1 2-1h3l3 1 2 1h2 2l2-1v-1-1l-9-6h2l1-2-1-1 3-1-8 2v1l1 1h2l-2 1-3 1h-1l1-2h-2v-1h2l-1-1h-2v-1h-2l-2 3-1 1h-1v2l-1 1-1 2 1 1v1h2l-1 1h-2v1l-2 1v-1-1h-2l-3 1 2 1h-1-1l-1-1-1 1 1 1 1 1h-1l1 1 1 1v1l-2-1 1 1-1 1v1l-1 1-1-1-1-2v-1l-3-4v-3l-6-4-2-2v-2h-1l-1 1v-1-1h-1l-2 1 1 3 4 4h2v1h-1l5 3v1l-1-1-2-1-1 2h2v1l-1 1-1 1h-1l1-2-1-1v-1l-4-2h-1l-1-1-2-2-1-1-1-2h-1l-1-1-4 3-4-1-2 1v1 1l-2 2h-2l-2 4v1l-1 1v1h-1l-2 2h-2-2l-1 1h-1-1v-2l-5 1 1-2v-1h-1l-1-1 2-4-1-4v-1l2-2 11 1 1-1v-5l-2-2-1-1-3-1v-2h2 3v-2l1 1 5-2v-2l4-1 2-4 4-1h1 1l1-1-1-4v-2-1-1h2l1-1h1v1l-1 1 1 1h1l-3 2 1 2v1h2v1l1-1h1l2 1 1 1 7-3h1v1h2l1-1 2-1v-2-2l1-1 1-1 2 2h1v-2l1-2h-1l-1-1v-1l2-1h2 2 2l2-1-2-1-9 1-1-1-2-1 1-3-1-2 1-2 6-5v-1l-2-2-3 1-2 2v2l-3 2-3 2-1 4 1 2 2 2-2 3h-2l-1 4-1 3h-2l-1 2h-2l-3-9-1-2-4 3-2 1-3-1v-3l-1-6 2-2 4-2 4-3 3-4 4-6 3-2 5-4 4-2 3 1 3-3h3l3-1 6 3-2 1 2 2 1-2 3 2 5 1 7 4 1 1v2l-2 2h-3l-7-2h-2l3 3v4l3 1h1v-1l-1-1 1-1 5 2 1-1-1-2 4-3h2l1 1 1-2-1-2 1-1-2-2 5 1 1 1-2 1v1l2 1h2l1-2 4-2 6-2h1l-2 2h3l1-1h3l3-1 2 2 2-3-2-1 1-1 5 1 3 1 6 3 1-2-2-1v-1h-2l1-2-1-2v-1l3-3 1-3 2-1 4 1 1 2-2 3 1 1 1 2-1 4 2 2-1 2-3 4 2 1 1-1 2-1v-1l2-2-1-2v-2h-2v-2l1-3-2-2 3-3v-2h1l1 2-1 3 2 1-1-3 3-1h4l3 2-1-3-1-4 12-1-2-2 2-2h2l4-2h4l1-1h36l1 1v1l-8 4 2 1 3 1 1-1 1 2 1-1h3 5l1 2 7 1v-3l4 1h3l3 1 1 2-1 2 2 2 3 2 1-4 3 2 3-1 4 1 1-1h3l-1-3 2-1 16 2 2 2 4 3 7-1h4l1 2v2l2 1 3-1h10l3 3 2-1-2-2 1-1 6 1h4l5 1zM516 23l-1 1-2-1h-2l-2-1 1-1 2-1 3 2zM366 15v3h-2v-1zM366 15h2l3 1-1 1h-1l-3 1zM525 22v3l3-2 2 1-1 3 2 2 2-2 1-3v-3h3 2l3 2v1l-1 2 1 2v1l-4 2-2 1-2-1-3 5-2 2h-3l-1 1v2h-2l-2 2-2 3-1 3v3h3v2l1 2h3l3 1 2 1 1 1 2 1 2 1h3 2v2 3l2 2 2 3 2-1v-3-3l-2-2 3-1 2-2 1-1v-2l-1-2-2-2 2-3-1-2-1-4 2-1 3 1h1l2-1 2 1 2 2v1h4l-1 2 1 4h2l1 2 3-2 1-3 1-1 6 9-1 1 3 2 1 1 3 1h1l1 3h1l1 1v2l-1 1-1 1-3 1-3 2h-11l-1 2-3 1-2 3-2 2 1-1 3-3 4-2h3l1 1-2 2 1 2 1 2 2 1h3l2-3v2l1 1-8 3-2 2h-1v-2l3-2h-3-2v1l-5 2-1 2h-1v1l1 1h1-1 1v1l-7 1h3l-3 1h-1 1l-1 2-1 1-1-1 1 2-1 1-1 2 1-2h-1l-1-2v1l1 1h-2 2l1 5-2 2-4 2-4 4-1 2 1 1 2 6-1 3h-1v-1h-1l-2-4v-1-1l-2-2-2 1-2-2-5 1h-1l1 1-2 1h-1l-2-1h-4l-5 2v1l-1 1 1 3-2 6 1 4 3 3 2 1 7-2 1-3 5-1h1v1l-1 1-1 2v2h-1v3l-1 1h7l3 1v2l-1 6 3 4h2l3-1 5 1 1-1h1v-1-1l1-1h3l3-2h1l-1 1h-1l1 1v1l-1 1 1 2 1-1v-1h-1v-2l3-1h-1l1-1 1 1h1l1 1v1h2 1l2 1h1l1-1h2 2-1v1h2l1 1v1l3 1 1 2 3 2h5l1 1h1l2 2h1v1l1 3h1v2l-1 1 1 1h3v2l1-1h2l3 1 1 1v1h2l3 1h3l3 1 2 2 1 1h2l1 3v3l-7 8-1 8v1 2l-2 3-1 2-1 1v1h-2-3l-5 3-2 2-1 5-1 1-2 4-1 1-2 1-2 5-2 1-2-1h-1-1-2l-1-1v1l2 1v2l1 1v1l-1 2-3 1-4 1-2-1 1 4-1 1h-2-2-1l1 2 1 1 1-1v1l-1 1-2 1v2 2h-2l-1 1-1 1 2 2h2l-1 2-2 2-1 2-2 1-1 1 1 3 1 1h-1-1l-1 1h-2v3h-1l-2-1-2-2-2-1-1-8 1-2 1-2-2-1 1-2 1-3h2l1-4-1-1-1 3h-1l1-3v-4l1-2v-2l-1-2h1l3-9v-7l1-3 1-14v-3l-2-1v-1l-8-5-1-1h1l-7-12-1-1-1-1-1-2 3-4v-1l-1 1-1-1h1l-1-2h1l1-3h1l1-1 1-2h1v-1l1-1-1-1v-4-1l-1-1v-1l-1-1h-1l-2 1 1 1-2 1v-1l-4-1v-1l-3-2v1-1h-1l-1-2h1l-4-3h1v-1h-2l-5-1-4-3-1-1h-1l-3 1-13-5-3-3-1-1h1v-2l-1-2-4-5h-2v-1-1l-1-1h-1v-2h-1l-1-1-1-1-2-4-3-1v3l6 6 2 5 2 2-1 1-1-1-3-3v-1-1l-5-4h1v-1l-1-1-1-1-3-7-2-2-4-1-7-11v-2-2-2l1-2v-4l-1-5v-1l2 1 1 2 1-1-1-1v-2l-5-4-3-1-1-2v-1l-2-1-1-2-2-2v-1l-1-1-1-1-1-2-2-2-1-2h-2-3l-2-1-3-3h-2l-3-1h-3l-3-1-2-1h-2v2l-6 2-1-1 1-3 2-1-1-1-6 6 2 1-2 2-2 1-2 1v1l-3 1v1l-12 4 6-4h2l5-4v-2l1-1h-2-1l-1 1-1-1v1l-1-2-2 1h-1v-1-1l-1-1h-2l-2-1h-1v-2l-1-1 3-5h1l1 1 2-2 1 1 1-1v-2h-1l1-1-3 1-2-1-2 1-3-1v-1l-3-2 3-1 4-1h1v1h4l-2-2-5-4-2-1 1-1h3l2-2 1-1 1-2h2l3-2 2 1 3-2 3 1 1 1 1-1 3 1 2 1h2l9 1h2l13 4 1-2 2-1 3 1 3-2h2l2 1 1-1v-1h2l3 3 2-2v2h2l1-1h2l3 1 4 1 3 1h1l3 1-3 2h3 5l2-1 2 2 2-1-2-2 1-1h2 2l1 1 2 1h2l3 1h3 2v-2h2l2 1v2l1-2h2l1-3-2-2-2-1v-4l2-2 2 1 2 1 3 4-2 1zM483 10l-1 2 4-1 3 1 2-1 1 1 2 3 1-1-1-4h1 2l2 2 1 3 1 2 2 2 4 1v1l-3 1 1 1-1 1h-3l-3-1-13 2-1-2-3-1-1 1-2-3 8-1-3-1-4 1-2-1-1-1 4-1h-3l-3-1 1-2 2-2 4-2zM500 9l-1 2-3-2 1-1h2zM551 10v1h-6-1l-2-2 1-1h4zM532 10l2 2 1-3 5-1 3 3v3l3-1 2-2 4 2 2 2v1l4-1 2 2 4 2 1 1 2 3-3 1 4 2 3 1 2 3h3v2l-3 3-3-1-2-3-3 1v1l5 4 1 3v2l-3-1-4-2 2 2 2 2 1 1-5-1-4-2-2-1v-1l-2-2-3-1v1h-5l-1-1 1-2h3 4l-1-1 1-2 2-2v-2l-1-1-3-1-3-1 1-1-2-2h-2l-1-1-1 1h-3l-13-2-2-1 2-2h-3v-3l1-3 2-1 5-1zM508 8h2 3l1 1-2 1 3 2-1 3-3 1h-1l-2-1-4-3v-1h4l-2-2zM302 10l-7-1 2-1h2l2 1zM521 11l-2 3h-2l-2-3 1-2v-1l2-1h4l3 1-2 3zM472 16l-5 1-1-1-4-2 4-6-2-2 6-1 3 1h4l2 1 2 2-2 1-5 2-2 2zM314 3l-2 2-3-1-3-1v-1h4zM520 4l-1 1h-3l-2-1 1-2 3-1 1 2zM304 2l-1 2h-7l-3 1-3-2 1-3h2 5zM511 0h1l1 1-1 3h-3l-2-1v-2l-3 1v-2zM494 0l1 1 1-1h2v2l-1 2h-6l-4 2h-3v-1l3-2h-8-2l2-3h2 5l3 2h3l-2-2h1 2zM149 18h-2-5l-1-2-3-1v-1l2-1-1-2 4-3h-2l5-3-1-2 4-2 6-1h14-2l-6 1-5 2-6 3-2 3-3 4v2zM518 0h7l3 1 2 1h3l2-1h4 3l2 1v2l-1 1-2 1-3-1-5 1h-3l-3-1-5-1-1-2v-2h-7zM638 0h2-10 10v19-2-1 2l-1 1 1 1v3l-3 2-5 1h-2l-2 1-3 3-3 2-7 2-1 2v2l-1 1-3 3 1 2-1 2-1 3h-2l-3-2h-4l-1-2-1-3-4-3v-2l-1-2-2-3v-2l-1-1 2-4 3-1v-1l1-3-5 2-2-1v-2l1-1h1 4l-3-2-2-1-2 1-1-1 2-3-5-7-2-2v-1l-5-2h-21 68z';

type GeoPoint = { lon: number; lat: number };
export type ProjectedPoint = { x: number; y: number };

type ColoLocation = GeoPoint & {
  code: FlagRegionCode;
  label: string;
};

// Privacy-preserving generalized domestic origin anchor.
const LOCAL_ORIGIN: GeoPoint = { lon: 115.6, lat: 32.2 };
const DIRECT_GATEWAY: GeoPoint = { lon: 121.47, lat: 31.23 };

const REGION_COORDS: Record<FlagRegionCode, GeoPoint> = {
  HK: { lon: 114.17, lat: 22.32 },
  TW: { lon: 121.56, lat: 25.03 },
  MO: { lon: 113.54, lat: 22.19 },
  CN: { lon: 121.47, lat: 31.23 },
  JP: { lon: 139.69, lat: 35.68 },
  KR: { lon: 126.98, lat: 37.57 },
  SG: { lon: 103.82, lat: 1.35 },
  US: { lon: -121.89, lat: 37.34 },
  CA: { lon: -79.38, lat: 43.65 },
  GB: { lon: -0.13, lat: 51.51 },
  DE: { lon: 8.68, lat: 50.11 },
  FR: { lon: 2.35, lat: 48.86 },
  NL: { lon: 4.9, lat: 52.37 },
  RU: { lon: 37.62, lat: 55.76 },
  AU: { lon: 151.21, lat: -33.87 },
  NZ: { lon: 174.76, lat: -36.85 },
  IN: { lon: 72.88, lat: 19.08 },
  ID: { lon: 106.85, lat: -6.21 },
  MY: { lon: 101.69, lat: 3.14 },
  TH: { lon: 100.5, lat: 13.76 },
  VN: { lon: 106.66, lat: 10.78 },
  PH: { lon: 120.98, lat: 14.6 },
  TR: { lon: 28.98, lat: 41.01 },
  BR: { lon: -46.63, lat: -23.55 },
  AR: { lon: -58.38, lat: -34.6 },
  MX: { lon: -99.13, lat: 19.43 },
  SE: { lon: 18.07, lat: 59.33 },
  NO: { lon: 10.75, lat: 59.91 },
  FI: { lon: 24.94, lat: 60.17 },
  CH: { lon: 8.54, lat: 47.37 },
  IT: { lon: 9.19, lat: 45.46 },
  ES: { lon: -3.7, lat: 40.42 },
  PL: { lon: 21.01, lat: 52.23 },
  IE: { lon: -6.26, lat: 53.35 },
  AE: { lon: 55.27, lat: 25.2 },
  ZA: { lon: 28.05, lat: -26.2 },
  UA: { lon: 30.52, lat: 50.45 },
  IL: { lon: 34.78, lat: 32.09 },
  CL: { lon: -70.67, lat: -33.45 },
  CO: { lon: -74.07, lat: 4.71 }
};

const COLO_COORDS: Record<string, ColoLocation> = {
  HKG: { lon: 114.17, lat: 22.32, code: 'HK', label: '中国香港' },
  TPE: { lon: 121.56, lat: 25.03, code: 'TW', label: '中国台湾' },
  KHH: { lon: 120.31, lat: 22.62, code: 'TW', label: '中国台湾' },
  MFM: { lon: 113.54, lat: 22.19, code: 'MO', label: '中国澳门' },
  NRT: { lon: 139.69, lat: 35.68, code: 'JP', label: '日本' },
  HND: { lon: 139.78, lat: 35.55, code: 'JP', label: '日本' },
  KIX: { lon: 135.5, lat: 34.69, code: 'JP', label: '日本' },
  FUK: { lon: 130.4, lat: 33.59, code: 'JP', label: '日本' },
  ICN: { lon: 126.98, lat: 37.57, code: 'KR', label: '韩国' },
  SEL: { lon: 126.98, lat: 37.57, code: 'KR', label: '韩国' },
  SIN: { lon: 103.82, lat: 1.35, code: 'SG', label: '新加坡' },
  SJC: { lon: -121.89, lat: 37.34, code: 'US', label: '美国' },
  SFO: { lon: -122.42, lat: 37.77, code: 'US', label: '美国' },
  LAX: { lon: -118.24, lat: 34.05, code: 'US', label: '美国' },
  SEA: { lon: -122.33, lat: 47.61, code: 'US', label: '美国' },
  PDX: { lon: -122.68, lat: 45.52, code: 'US', label: '美国' },
  PHX: { lon: -112.07, lat: 33.45, code: 'US', label: '美国' },
  DFW: { lon: -96.8, lat: 32.78, code: 'US', label: '美国' },
  ORD: { lon: -87.63, lat: 41.88, code: 'US', label: '美国' },
  IAD: { lon: -77.46, lat: 38.95, code: 'US', label: '美国' },
  EWR: { lon: -74.17, lat: 40.69, code: 'US', label: '美国' },
  JFK: { lon: -73.78, lat: 40.64, code: 'US', label: '美国' },
  NYC: { lon: -74.01, lat: 40.71, code: 'US', label: '美国' },
  MIA: { lon: -80.19, lat: 25.76, code: 'US', label: '美国' },
  ATL: { lon: -84.39, lat: 33.75, code: 'US', label: '美国' },
  YVR: { lon: -123.12, lat: 49.28, code: 'CA', label: '加拿大' },
  YYZ: { lon: -79.38, lat: 43.65, code: 'CA', label: '加拿大' },
  YUL: { lon: -73.57, lat: 45.5, code: 'CA', label: '加拿大' },
  LHR: { lon: -0.13, lat: 51.51, code: 'GB', label: '英国' },
  MAN: { lon: -2.24, lat: 53.48, code: 'GB', label: '英国' },
  FRA: { lon: 8.68, lat: 50.11, code: 'DE', label: '德国' },
  MUC: { lon: 11.58, lat: 48.14, code: 'DE', label: '德国' },
  BER: { lon: 13.4, lat: 52.52, code: 'DE', label: '德国' },
  CDG: { lon: 2.35, lat: 48.86, code: 'FR', label: '法国' },
  MRS: { lon: 5.37, lat: 43.3, code: 'FR', label: '法国' },
  AMS: { lon: 4.9, lat: 52.37, code: 'NL', label: '荷兰' },
  ZRH: { lon: 8.54, lat: 47.37, code: 'CH', label: '瑞士' },
  ARN: { lon: 18.07, lat: 59.33, code: 'SE', label: '瑞典' },
  OSL: { lon: 10.75, lat: 59.91, code: 'NO', label: '挪威' },
  HEL: { lon: 24.94, lat: 60.17, code: 'FI', label: '芬兰' },
  MXP: { lon: 9.19, lat: 45.46, code: 'IT', label: '意大利' },
  MAD: { lon: -3.7, lat: 40.42, code: 'ES', label: '西班牙' },
  WAW: { lon: 21.01, lat: 52.23, code: 'PL', label: '波兰' },
  DUB: { lon: -6.26, lat: 53.35, code: 'IE', label: '爱尔兰' },
  SVO: { lon: 37.62, lat: 55.76, code: 'RU', label: '俄罗斯' },
  VVO: { lon: 131.89, lat: 43.12, code: 'RU', label: '俄罗斯' },
  KHV: { lon: 135.07, lat: 48.48, code: 'RU', label: '俄罗斯' },
  SYD: { lon: 151.21, lat: -33.87, code: 'AU', label: '澳大利亚' },
  MEL: { lon: 144.96, lat: -37.81, code: 'AU', label: '澳大利亚' },
  AKL: { lon: 174.76, lat: -36.85, code: 'NZ', label: '新西兰' },
  BOM: { lon: 72.88, lat: 19.08, code: 'IN', label: '印度' },
  DEL: { lon: 77.21, lat: 28.61, code: 'IN', label: '印度' },
  CGK: { lon: 106.85, lat: -6.21, code: 'ID', label: '印度尼西亚' },
  KUL: { lon: 101.69, lat: 3.14, code: 'MY', label: '马来西亚' },
  BKK: { lon: 100.5, lat: 13.76, code: 'TH', label: '泰国' },
  SGN: { lon: 106.66, lat: 10.78, code: 'VN', label: '越南' },
  MNL: { lon: 120.98, lat: 14.6, code: 'PH', label: '菲律宾' },
  IST: { lon: 28.98, lat: 41.01, code: 'TR', label: '土耳其' },
  DXB: { lon: 55.27, lat: 25.2, code: 'AE', label: '阿联酋' },
  GRU: { lon: -46.63, lat: -23.55, code: 'BR', label: '巴西' },
  EZE: { lon: -58.38, lat: -34.6, code: 'AR', label: '阿根廷' },
  MEX: { lon: -99.13, lat: 19.43, code: 'MX', label: '墨西哥' },
  JNB: { lon: 28.05, lat: -26.2, code: 'ZA', label: '南非' },
  KBP: { lon: 30.52, lat: 50.45, code: 'UA', label: '乌克兰' },
  TLV: { lon: 34.78, lat: 32.09, code: 'IL', label: '以色列' },
  SCL: { lon: -70.67, lat: -33.45, code: 'CL', label: '智利' },
  BOG: { lon: -74.07, lat: 4.71, code: 'CO', label: '哥伦比亚' }
};

const CITY_GEO_HINTS: Array<{ pattern: RegExp; colo: keyof typeof COLO_COORDS }> = [
  { pattern: /洛杉矶|洛杉磯|los\s*angeles/i, colo: 'LAX' },
  { pattern: /圣何塞|聖何塞|硅谷|san\s*jose|silicon\s*valley/i, colo: 'SJC' },
  { pattern: /旧金山|舊金山|san\s*francisco/i, colo: 'SFO' },
  { pattern: /西雅图|西雅圖|seattle/i, colo: 'SEA' },
  { pattern: /纽约|紐約|new\s*york/i, colo: 'NYC' },
  { pattern: /弗吉尼亚|阿什本|华盛顿|ashburn|virginia/i, colo: 'IAD' },
  { pattern: /芝加哥|chicago/i, colo: 'ORD' },
  { pattern: /达拉斯|達拉斯|dallas/i, colo: 'DFW' },
  { pattern: /迈阿密|miami/i, colo: 'MIA' },
  { pattern: /大阪|osaka/i, colo: 'KIX' },
  { pattern: /东京|東京|tokyo/i, colo: 'NRT' },
  { pattern: /温哥华|溫哥華|vancouver/i, colo: 'YVR' },
  { pattern: /多伦多|多倫多|toronto/i, colo: 'YYZ' },
  { pattern: /墨尔本|melbourne/i, colo: 'MEL' },
  { pattern: /悉尼|sydney/i, colo: 'SYD' },
  { pattern: /海参崴|伯力/i, colo: 'KHV' }
];

const GLOBAL_HUBS: Array<{ id: string; point: GeoPoint }> = [
  { id: 'SJC', point: { lon: -121.89, lat: 37.34 } },
  { id: 'FRA', point: { lon: 8.68, lat: 50.11 } },
  { id: 'SIN', point: { lon: 103.82, lat: 1.35 } },
  { id: 'NRT', point: { lon: 139.69, lat: 35.68 } },
  { id: 'NYC', point: { lon: -74.01, lat: 40.71 } },
  { id: 'LHR', point: { lon: -0.13, lat: 51.51 } },
  { id: 'SYD', point: { lon: 151.21, lat: -33.87 } }
];

function millerY(latDeg: number): number {
  const rad = (Math.max(-80, Math.min(80, latDeg)) * Math.PI) / 180;
  return 1.25 * Math.log(Math.tan(Math.PI / 4 + 0.4 * rad));
}

const Y_TOP = millerY(LAT_MAX);
const Y_BOT = millerY(LAT_MIN);

export function projectGeo(point: GeoPoint): ProjectedPoint {
  let nlon = point.lon;
  while (nlon < LON_MIN) nlon += 360;
  while (nlon >= LON_MIN + 360) nlon -= 360;
  const x = ((nlon - LON_MIN) / 360) * MAP_WIDTH;
  const clampedLat = Math.max(LAT_MIN, Math.min(LAT_MAX, point.lat));
  const my = millerY(clampedLat);
  const y = ((Y_TOP - my) / (Y_TOP - Y_BOT)) * MAP_HEIGHT;
  return { x: Number(x.toFixed(1)), y: Number(y.toFixed(1)) };
}

const ORIGIN_PT = projectGeo(LOCAL_ORIGIN);
const PROJECTED_HUBS = GLOBAL_HUBS.map((hub) => ({ id: hub.id, ...projectGeo(hub.point) }));

type ResolvedDestination = {
  point: ProjectedPoint;
  code: FlagRegionCode | null;
  label: string;
  colo?: string;
  direct?: boolean;
  known: boolean;
};

function resolveExitDestination(snapshot: AppSnapshot, phase: RoutePhase): ResolvedDestination {
  const network = snapshot.network;
  const direct = snapshot.mode === 'direct' || snapshot.strategy === 'direct';
  if (direct && (phase === 'running' || phase === 'switching')) {
    return {
      point: projectGeo(DIRECT_GATEWAY),
      code: 'CN',
      label: '直连出口',
      direct: true,
      known: true
    };
  }

  const rawColo = network?.colo?.trim();
  const coloUpper = rawColo?.toUpperCase();
  if (coloUpper && COLO_COORDS[coloUpper]) {
    const loc = COLO_COORDS[coloUpper];
    return {
      point: projectGeo(loc),
      code: loc.code,
      label: network?.region || loc.label,
      colo: rawColo,
      known: true
    };
  }

  const haystack = `${network?.region ?? ''} ${rawColo ?? ''} ${snapshot.currentNode}`;
  for (const hint of CITY_GEO_HINTS) {
    if (hint.pattern.test(haystack)) {
      const loc = COLO_COORDS[hint.colo];
      return {
        point: projectGeo(loc),
        code: loc.code,
        label: network?.region || loc.label,
        colo: rawColo,
        known: true
      };
    }
  }

  const coloMatch = /(?<![a-zA-Z])([A-Z]{3})(?![a-zA-Z])/.exec(haystack.toUpperCase());
  if (coloMatch && COLO_COORDS[coloMatch[1]]) {
    const loc = COLO_COORDS[coloMatch[1]];
    return {
      point: projectGeo(loc),
      code: loc.code,
      label: network?.region || loc.label,
      colo: rawColo,
      known: true
    };
  }

  const flagCode = resolveNodeFlagCode(haystack);
  if (flagCode) {
    return {
      point: projectGeo(REGION_COORDS[flagCode]),
      code: flagCode,
      label: network?.region || FLAG_REGION_LABELS[flagCode],
      colo: rawColo,
      known: true
    };
  }

  return {
    point: projectGeo(REGION_COORDS.JP),
    code: null,
    label: network?.region || rawColo || '代理出口',
    colo: rawColo,
    known: false
  };
}

function buildArcGeometry(from: ProjectedPoint, to: ProjectedPoint, curveScale = 0.24) {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const dist = Math.hypot(dx, dy);
  if (dist < 1) {
    return {
      d: `M ${from.x} ${from.y} L ${to.x} ${to.y}`,
      roundTripD: `M ${from.x} ${from.y} L ${to.x} ${to.y}`,
      midX: from.x,
      midY: from.y
    };
  }

  const lift = Math.min(54, Math.max(10, dist * curveScale));
  let cx: number;
  let cy: number;

  if (Math.abs(dx) >= Math.abs(dy) * 0.75) {
    cx = (from.x + to.x) / 2;
    cy = Math.max(12, (from.y + to.y) / 2 - lift);
  } else {
    let nx = -dy / dist;
    let ny = dx / dist;
    if (nx < 0) {
      nx = -nx;
      ny = -ny;
    }
    cx = (from.x + to.x) / 2 + nx * lift * 0.85;
    cy = Math.max(12, (from.y + to.y) / 2 + ny * lift * 0.4 - lift * 0.2);
  }

  cx = Number(cx.toFixed(1));
  cy = Number(cy.toFixed(1));
  const midX = Number((0.25 * from.x + 0.5 * cx + 0.25 * to.x).toFixed(1));
  const midY = Number((0.25 * from.y + 0.5 * cy + 0.25 * to.y).toFixed(1));
  return {
    d: `M ${from.x} ${from.y} Q ${cx} ${cy} ${to.x} ${to.y}`,
    roundTripD: `M ${from.x} ${from.y} Q ${cx} ${cy} ${to.x} ${to.y} Q ${cx} ${cy} ${from.x} ${from.y}`,
    midX,
    midY
  };
}

export function computeAdaptiveViewBox(
  origin: ProjectedPoint,
  destPoint: ProjectedPoint,
  arcMid: ProjectedPoint,
  active: boolean,
  containerAspect = MAP_WIDTH / MAP_HEIGHT
): MapViewBox {
  if (!active) return GLOBAL_VIEW_BOX;

  const aspect = Math.max(
    1.35,
    Math.min(2.8, Number.isFinite(containerAspect) && containerAspect > 0 ? containerAspect : MAP_WIDTH / MAP_HEIGHT)
  );
  const minX = Math.min(origin.x, destPoint.x, arcMid.x);
  const maxX = Math.max(origin.x, destPoint.x, arcMid.x);
  const minY = Math.min(origin.y, destPoint.y, arcMid.y);
  const maxY = Math.max(origin.y, destPoint.y, arcMid.y);

  const spanX = maxX - minX;
  const spanY = maxY - minY;
  const padX = Math.max(44, spanX * 0.24);
  const padTop = Math.max(34, spanY * 0.34);
  const padBottom = Math.max(28, spanY * 0.3);

  let w = Math.max(MIN_VIEW_WIDTH, spanX + padX * 2);
  let h = Math.max(MIN_VIEW_WIDTH / aspect, spanY + padTop + padBottom);

  if (w / h < aspect) {
    w = h * aspect;
  } else {
    h = w / aspect;
  }

  if (w > MAP_WIDTH) {
    w = MAP_WIDTH;
    h = Math.min(MAP_HEIGHT, w / aspect);
  }
  if (h > MAP_HEIGHT) {
    h = MAP_HEIGHT;
    w = Math.min(MAP_WIDTH, h * aspect);
  }

  if (w >= MAP_WIDTH * 0.94 && h >= MAP_HEIGHT * 0.94) {
    return GLOBAL_VIEW_BOX;
  }

  const centerX = (minX + maxX) / 2;
  const centerY = (minY + maxY) / 2 - (padTop - padBottom) * 0.25;
  const x = Math.max(0, Math.min(MAP_WIDTH - w, centerX - w / 2));
  const y = Math.max(0, Math.min(MAP_HEIGHT - h, centerY - h / 2));

  return {
    x: Number(x.toFixed(1)),
    y: Number(y.toFixed(1)),
    w: Number(w.toFixed(1)),
    h: Number(h.toFixed(1))
  };
}

function sameViewBox(a: MapViewBox, b: MapViewBox): boolean {
  return (
    Math.abs(a.x - b.x) < 0.2 && Math.abs(a.y - b.y) < 0.2 && Math.abs(a.w - b.w) < 0.2 && Math.abs(a.h - b.h) < 0.2
  );
}

function useReducedMotion(): boolean {
  const [reducedMotion, setReducedMotion] = useState(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false;
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  });

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    const onChange = (event: MediaQueryListEvent) => setReducedMotion(event.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  return reducedMotion;
}

function useAnimatedViewBox(target: MapViewBox, reducedMotion: boolean): MapViewBox {
  const [current, setCurrent] = useState<MapViewBox>(target);
  const currentRef = useRef<MapViewBox>(target);

  useEffect(() => {
    if (sameViewBox(currentRef.current, target)) return;

    const hidden = typeof document !== 'undefined' && document.hidden;
    if (reducedMotion || hidden || typeof requestAnimationFrame !== 'function') {
      currentRef.current = target;
      setCurrent(target);
      return;
    }

    const from = currentRef.current;
    let rafId = 0;
    let startedAt: number | null = null;

    const tick = (timestamp: number) => {
      if (startedAt === null) startedAt = timestamp;
      const rawT = Math.min(1, (timestamp - startedAt) / VIEWBOX_TRANSITION_MS);
      const eased = 1 - Math.pow(1 - rawT, 3.2);
      const next: MapViewBox =
        rawT >= 1
          ? target
          : {
              x: Number((from.x + (target.x - from.x) * eased).toFixed(2)),
              y: Number((from.y + (target.y - from.y) * eased).toFixed(2)),
              w: Number((from.w + (target.w - from.w) * eased).toFixed(2)),
              h: Number((from.h + (target.h - from.h) * eased).toFixed(2))
            };
      currentRef.current = next;
      setCurrent(next);
      if (rawT < 1) {
        rafId = requestAnimationFrame(tick);
      }
    };

    rafId = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(rafId);
  }, [target, reducedMotion]);

  return current;
}

function selectAuxiliaryHubs(exitPt: ProjectedPoint): Array<{ id: string; x: number; y: number }> {
  const candidates = PROJECTED_HUBS.filter((hub) => {
    const distToExit = Math.hypot(hub.x - exitPt.x, hub.y - exitPt.y);
    const distToOrigin = Math.hypot(hub.x - ORIGIN_PT.x, hub.y - ORIGIN_PT.y);
    return distToExit >= 54 && distToOrigin >= 36;
  });

  const picked: Array<{ id: string; x: number; y: number }> = [];
  for (const hub of candidates) {
    if (picked.length >= 3) break;
    const tooClose = picked.some((chosen) => Math.hypot(chosen.x - hub.x, chosen.y - hub.y) < 76);
    if (!tooClose) picked.push(hub);
  }
  return picked;
}

function useCanAnimateRoute(active: boolean, reducedMotion: boolean): boolean {
  const [hidden, setHidden] = useState(() => (typeof document !== 'undefined' ? document.hidden : false));

  useEffect(() => {
    if (typeof document === 'undefined') return;
    const onVisibility = () => setHidden(document.hidden);
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, []);

  return active && !hidden && !reducedMotion;
}

function formatTakeoverMode(snapshot: AppSnapshot): string {
  const tunEnabled = snapshot.features?.tunEnabled ?? false;
  const systemProxyEnabled = snapshot.features?.systemProxyEnabled ?? false;
  if (tunEnabled && systemProxyEnabled) return 'TUN + 系统代理';
  if (tunEnabled) return 'TUN 虚拟网卡';
  if (systemProxyEnabled) return '系统代理';
  return '仅本地端口';
}

function formatDelayBadge(
  health: CurrentNodeHealth | undefined,
  running: boolean
): { text: string; tone: 'success' | 'warning' | 'danger' | 'testing' } | null {
  if (!running || !health) return null;
  if (health.delayStatus === 'testing') return { text: '测速中', tone: 'testing' };
  if (health.delayStatus === 'failed') return { text: '延迟异常', tone: 'danger' };
  if (typeof health.delay !== 'number') return null;
  const tone = health.delay <= 120 ? 'success' : health.delay <= 260 ? 'warning' : 'danger';
  return { text: `${health.delay} ms`, tone };
}

function formatAvailabilityBadge(
  health: CurrentNodeHealth | undefined,
  running: boolean
): { label: string; tone: 'success' | 'warning' | 'danger' } | null {
  const availability = health?.availability;
  if (!running || !availability || availability.status !== 'measured') return null;
  if (availability.tone === 'danger') return { label: '不良', tone: 'danger' };
  if (availability.tone === 'warning') return { label: '一般', tone: 'warning' };
  return { label: '优秀', tone: 'success' };
}

function formatRegionColoTitle(dest: ResolvedDestination, network: NetworkOverview | undefined): string {
  if (dest.direct) return '直连出口';
  const region = dest.label;
  const colo = network?.colo?.trim();
  if (colo && colo.toLowerCase() !== region.toLowerCase()) {
    return `${region} · ${colo}`;
  }
  return region;
}

export function WorldRouteMap({ snapshot, phase }: { snapshot: AppSnapshot; phase: RoutePhase }) {
  const uid = useId().replace(/:/g, '');
  const stageRef = useRef<HTMLDivElement>(null);
  const [stageAspect, setStageAspect] = useState(MAP_WIDTH / MAP_HEIGHT);
  const reducedMotion = useReducedMotion();

  useEffect(() => {
    const stage = stageRef.current;
    if (!stage || typeof ResizeObserver !== 'function') return;
    const update = () => {
      if (stage.clientWidth > 0 && stage.clientHeight > 0) {
        const next = Number((stage.clientWidth / stage.clientHeight).toFixed(3));
        setStageAspect((prev) => (Math.abs(prev - next) < 0.03 ? prev : next));
      }
    };
    const observer = new ResizeObserver(update);
    observer.observe(stage);
    update();
    return () => observer.disconnect();
  }, []);

  const running = snapshot.status === 'running';
  const showActiveRoute = phase === 'running' || phase === 'switching' || phase === 'starting' || phase === 'stopping';
  const showFailedRoute = phase === 'failed';
  const hasFramedRoute = showActiveRoute || showFailedRoute;
  const dest = useMemo(() => resolveExitDestination(snapshot, phase), [snapshot, phase]);
  const mainArc = useMemo(() => buildArcGeometry(ORIGIN_PT, dest.point, dest.direct ? 0.16 : 0.24), [dest]);
  const targetViewBox = useMemo(
    () =>
      computeAdaptiveViewBox(
        ORIGIN_PT,
        dest.point,
        { x: mainArc.midX, y: mainArc.midY },
        hasFramedRoute && dest.known,
        stageAspect
      ),
    [dest.point, dest.known, mainArc.midX, mainArc.midY, hasFramedRoute, stageAspect]
  );
  const viewBox = useAnimatedViewBox(targetViewBox, reducedMotion);
  const zoomScale = Math.max(0.32, Math.min(1, viewBox.w / MAP_WIDTH));
  const zoomMode = !hasFramedRoute || !dest.known ? 'global' : viewBox.w <= MAP_WIDTH * 0.52 ? 'regional' : 'corridor';

  const auxArcs = useMemo(() => {
    if (phase !== 'running' || dest.direct) return [];
    return selectAuxiliaryHubs(dest.point).map((hub) => ({
      id: hub.id,
      x: hub.x,
      y: hub.y,
      d: buildArcGeometry(dest.point, hub, 0.2).d
    }));
  }, [phase, dest]);

  const animatePlane = useCanAnimateRoute(phase === 'running', reducedMotion);
  const delayBadge = formatDelayBadge(snapshot.nodeHealth, running);
  const availabilityBadge = formatAvailabilityBadge(snapshot.nodeHealth, running);
  const takeover = formatTakeoverMode(snapshot);
  const dnsMode = snapshot.network?.dnsMode;
  const publicIP = running ? snapshot.network?.publicIP : undefined;
  const exitSummary = formatRegionColoTitle(dest, snapshot.network);
  const flightPathId = `${uid}-flight`;
  const arcGradId = `${uid}-arc`;

  const hubRadius = Number((1.7 * zoomScale).toFixed(2));
  const auxDotRadius = Number((2.1 * zoomScale).toFixed(2));
  const pinRingRadius = Number((5.2 * zoomScale).toFixed(2));
  const originCoreRadius = Number((2.6 * zoomScale).toFixed(2));
  const destCoreRadius = Number((2.7 * zoomScale).toFixed(2));
  const breathRadius = Number((6.2 * zoomScale).toFixed(2));
  const planeScale = Number((1.36 * zoomScale).toFixed(3));
  const breakScale = Number(zoomScale.toFixed(3));

  const ariaDescription =
    phase === 'running'
      ? `本地到${dest.label}的代理航线`
      : phase === 'failed'
        ? '代理线路连接异常'
        : phase === 'starting' || phase === 'switching'
          ? `正在建立到${dest.label}的连接`
          : '全球节点航线地图';

  return (
    <div
      className={`route-map-panel world-map-panel is-${phase}`}
      data-route-phase={phase}
      data-zoom-mode={zoomMode}
      data-zoom-level={(MAP_WIDTH / viewBox.w).toFixed(2)}
    >
      <div className="world-map-stage" ref={stageRef}>
        <svg
          className="world-map-svg"
          viewBox={`${viewBox.x} ${viewBox.y} ${viewBox.w} ${viewBox.h}`}
          preserveAspectRatio="xMidYMid meet"
          role="img"
          aria-label={ariaDescription}
        >
          <defs>
            <linearGradient
              id={arcGradId}
              x1={ORIGIN_PT.x}
              y1={ORIGIN_PT.y}
              x2={dest.point.x}
              y2={dest.point.y}
              gradientUnits="userSpaceOnUse"
            >
              <stop offset="0%" className="route-grad-start" />
              <stop offset="100%" className="route-grad-end" />
            </linearGradient>
            {animatePlane && <path id={flightPathId} d={mainArc.roundTripD} />}
          </defs>

          <g className="world-map-graticule" aria-hidden="true">
            <line x1="0" y1="56" x2={MAP_WIDTH} y2="56" vectorEffect="non-scaling-stroke" />
            <line x1="0" y1="112" x2={MAP_WIDTH} y2="112" vectorEffect="non-scaling-stroke" />
            <line x1="0" y1="168" x2={MAP_WIDTH} y2="168" vectorEffect="non-scaling-stroke" />
            <line x1="0" y1="224" x2={MAP_WIDTH} y2="224" vectorEffect="non-scaling-stroke" />
            <line x1="128" y1="0" x2="128" y2={MAP_HEIGHT} vectorEffect="non-scaling-stroke" />
            <line x1="256" y1="0" x2="256" y2={MAP_HEIGHT} vectorEffect="non-scaling-stroke" />
            <line x1="384" y1="0" x2="384" y2={MAP_HEIGHT} vectorEffect="non-scaling-stroke" />
            <line x1="512" y1="0" x2="512" y2={MAP_HEIGHT} vectorEffect="non-scaling-stroke" />
          </g>

          <path className="world-map-land" d={WORLD_LAND_PATH} vectorEffect="non-scaling-stroke" aria-hidden="true" />

          <g className="world-map-hubs" aria-hidden="true">
            {PROJECTED_HUBS.map((hub) => (
              <circle key={hub.id} cx={hub.x} cy={hub.y} r={hubRadius} />
            ))}
          </g>

          {auxArcs.length > 0 && (
            <g className="world-map-aux-arcs" aria-hidden="true">
              {auxArcs.map((arc) => (
                <g key={arc.id}>
                  <path className="world-map-aux-arc" d={arc.d} vectorEffect="non-scaling-stroke" />
                  <circle className="world-map-aux-dot" cx={arc.x} cy={arc.y} r={auxDotRadius} />
                </g>
              ))}
            </g>
          )}

          {(showActiveRoute || showFailedRoute) && (
            <>
              <path className="route-map-track" d={mainArc.d} pathLength={1} vectorEffect="non-scaling-stroke" />
              <path
                className="route-map-flow"
                d={mainArc.d}
                pathLength={1}
                vectorEffect="non-scaling-stroke"
                stroke={phase === 'running' ? `url(#${arcGradId})` : undefined}
              />
            </>
          )}

          {showFailedRoute && (
            <g
              className="route-map-break"
              transform={`translate(${mainArc.midX}, ${mainArc.midY}) scale(${breakScale})`}
            >
              <circle r="7" vectorEffect="non-scaling-stroke" />
              <path d="M-2.6 -2.6 L2.6 2.6 M2.6 -2.6 L-2.6 2.6" vectorEffect="non-scaling-stroke" />
            </g>
          )}

          {animatePlane && (
            <g className="world-map-plane" aria-hidden="true">
              <animateMotion
                dur="8.4s"
                repeatCount="indefinite"
                rotate="auto"
                calcMode="spline"
                keyPoints="0;0.5;0.5;1;1"
                keyTimes="0;0.43;0.5;0.93;1"
                keySplines="0.42 0 0.2 1;0 0 1 1;0.42 0 0.2 1;0 0 1 1"
              >
                <mpath href={`#${flightPathId}`} />
              </animateMotion>
              <animate
                attributeName="opacity"
                dur="8.4s"
                repeatCount="indefinite"
                values="0;0.96;0.96;0;0;0.96;0.96;0;0"
                keyTimes="0;0.04;0.39;0.44;0.5;0.54;0.89;0.94;1"
              />
              <path
                className="world-map-plane-shape"
                d="M5.6 0 L1.7 -1.1 L-1.8 -5.1 L-3.1 -5.1 L-1.2 -1.0 L-4.1 -0.8 L-5.3 -2.3 L-6.1 -2.3 L-5.4 0 L-6.1 2.3 L-5.3 2.3 L-4.1 0.8 L-1.2 1.0 L-3.1 5.1 L-1.8 5.1 L1.7 1.1 Z"
                transform={`scale(${planeScale})`}
                vectorEffect="non-scaling-stroke"
              />
            </g>
          )}

          <g className="route-pin route-pin-origin">
            <circle
              className="route-pin-ring"
              cx={ORIGIN_PT.x}
              cy={ORIGIN_PT.y}
              r={pinRingRadius}
              vectorEffect="non-scaling-stroke"
            />
            <circle className="route-pin-core" cx={ORIGIN_PT.x} cy={ORIGIN_PT.y} r={originCoreRadius} />
          </g>

          {(showActiveRoute || showFailedRoute || dest.known) && (
            <g className={`route-pin route-pin-dest${!showActiveRoute && !showFailedRoute ? ' is-idle-preview' : ''}`}>
              {showActiveRoute && (
                <circle className="route-pin-breath" cx={dest.point.x} cy={dest.point.y} r={breathRadius} />
              )}
              <circle
                className="route-pin-ring"
                cx={dest.point.x}
                cy={dest.point.y}
                r={pinRingRadius}
                vectorEffect="non-scaling-stroke"
              />
              <circle className="route-pin-core" cx={dest.point.x} cy={dest.point.y} r={destCoreRadius} />
            </g>
          )}
        </svg>

        {(showActiveRoute || showFailedRoute) && (
          <div className="world-map-overlay-top">
            <div className="world-map-badge">
              {dest.code && !showFailedRoute && <FlagIcon code={dest.code} size="sm" />}
              <span className="world-map-badge-region" title={exitSummary}>
                {showFailedRoute
                  ? '线路不可达'
                  : phase === 'starting'
                    ? '正在建立线路'
                    : phase === 'stopping'
                      ? '正在断开线路'
                      : exitSummary}
              </span>
              {delayBadge && (
                <>
                  <span className="world-map-badge-sep" aria-hidden="true">
                    ·
                  </span>
                  <span className={`world-map-badge-delay is-${delayBadge.tone}`}>{delayBadge.text}</span>
                </>
              )}
              {availabilityBadge && !showFailedRoute && (
                <>
                  <span className="world-map-badge-sep" aria-hidden="true">
                    ·
                  </span>
                  <span
                    className={`world-map-badge-delay is-${availabilityBadge.tone}`}
                    aria-label={`可用度 ${availabilityBadge.label}`}
                  >
                    可用 {availabilityBadge.label}
                  </span>
                </>
              )}
            </div>
          </div>
        )}

        <div className="world-map-overlay-bottom">
          {publicIP ? (
            <span className="world-map-chip world-map-ip is-mono" title={`出口 IP ${publicIP}`}>
              {publicIP}
            </span>
          ) : (
            <span />
          )}
          <span className="world-map-chip world-map-takeover" title={dnsMode ? `${takeover} · ${dnsMode}` : takeover}>
            {running && dnsMode ? `${takeover} · ${dnsMode}` : takeover}
          </span>
        </div>
      </div>
    </div>
  );
}
