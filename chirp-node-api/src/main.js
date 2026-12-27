import {createSession , signedRequest ,validateSession} from './client.js'
import { chirp } from './state.js';
import { chromium } from 'playwright';

const browser = await chromium.launch({
    headless: false,
    devtools: true
});

const page = await browser.newPage();

await createSession(chirp.baseUrl, chirp.token);
await validateSession(page);

export const lookup = (q) =>
  signedRequest("GET", `/api/v1/typeahead?q=${encodeURIComponent(q)}`, {
    protoType: "TA",
    page,
  });

export const searchPosts = (q) =>
  signedRequest("GET", `/api/v1/search/posts?q=${encodeURIComponent(q)}`, {
    protoType: "Resp",
    page,
  });
