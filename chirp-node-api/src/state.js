import { settings } from './config.js';

export const chirp = {
  baseUrl: settings.baseUrl,
  testerKey: settings.testerKey,
  token: "",
  seq: 0,
  edge: null,
  headers: {},
  validUntil: 0,
  sessionExpiresAt: 0,
  schema: { PL: null, PT: 0 },
};
