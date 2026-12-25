/**
 * Every error the client throws. Messages and fields never hold a key, a token
 * or a response body.
 *
 * code: invalid_config, invalid_argument, unsupported, network, timeout,
 *       http_error, rate_limited or invalid_response
 */
export class ChirpError extends Error {
  constructor(code, message, details = {}) {
    super(message);
    this.name = 'ChirpError';
    this.code = code;
    Object.assign(this, details);
  }
}
