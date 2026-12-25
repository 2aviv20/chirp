import { ChirpError } from './errors.js';

/**
 * The parts of app.js that come from the service's own boot script. The client
 * reaches them only through this interface:
 *
 *   validate({ token })             -> { ttlMs }, how long the session may be used
 *   sign({ method, path, token })   -> extra headers for a signed request
 *   decode(bytes, type)             -> the object in a Protobuf response
 *
 * The local version does none of it, because the mock server needs none of it.
 */
export const localIntegration = {
  async validate() { return { ttlMs: Infinity }; },
  sign() { return {}; },
  decode() {
    throw new ChirpError('unsupported', 'Protobuf responses need a supported upstream integration');
  },
};

/**
 * The live version stops once a session is open, so that no request goes out
 * without the device check and signature that the service expects.
 */
export const liveIntegration = {
  ...localIntegration,
  async validate() {
    throw new ChirpError('unsupported', 'the device check needs a supported upstream integration');
  },
};
