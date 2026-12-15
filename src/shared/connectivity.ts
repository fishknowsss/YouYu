import catalog from '../../native/mygo/internal/biz/connectivity.json';
import type { ConnectivityCategory, ConnectivityServiceKey } from './ipc';

type Service = { key: ConnectivityServiceKey; name: string; url: string; category: ConnectivityCategory };
export const connectivityServices: readonly Service[] = catalog as Service[];
