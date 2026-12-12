/**
 * Secret Message Retrieval Interface
 * 
 * Provides slider-based confirmation UI for retrieving one-time secret messages
 * from the /secret API endpoint. Supports both text messages and file downloads
 * with automatic base64 decoding. All event handlers are CSP-compliant.
 */

import { $, isValidLanguage, primaryLanguageTag, setupLanguage, translate, whenLanguageReady } from './utils.js';

// Initialize clipboard and language manager on DOMContentLoaded
document.addEventListener('DOMContentLoaded', function() {
    // Initialize clipboard functionality
    new ClipboardJS('.btn');

    // Initialize language manager; dynamic error rendering awaits it through
    // whenLanguageReady(), which also covers in-flight language switches
    setupLanguage();
});

const slider = $('#myRange');
const clearButton = $('#clear-message');
const newMessageButton = $('.encrypt[name="newMsg"]');
let revealRequest;

function clearMessage() {
    revealRequest?.abort();
    $('#textarea1').value = '';
    $('.input-field').classList.add('hidden');
    $('.clipboard').classList.add('hidden');
    clearButton.classList.add('hidden');
    $('.slidecontainer').classList.add('hidden');
    $('.button').classList.remove('hidden');
    slider.value = 0;
    slider.disabled = true;
}

clearButton.addEventListener('click', () => {
    clearMessage();
    newMessageButton.focus();
});
window.addEventListener('pagehide', () => {
    if (revealRequest) {
        clearMessage();
    }
});
window.addEventListener('pageshow', event => {
    if (event.persisted && revealRequest) {
        clearMessage();
    }
});

// Slider input handler
slider.addEventListener('input', function() {
    if (this.value === '100') { // slider.value returns string
        showSecret();
    }
});

// New message button handler
newMessageButton.addEventListener('click', async function() {
    // Ensure the language manifest has been loaded so isValidLanguage() is accurate.
    await whenLanguageReady();

    // Navigate straight to /msg rather than through the root redirect
    // (which now forwards the query string): the current URL carries the
    // consumed one-time token/filetoken/filename parameters, and they must
    // not leak into the creation page's navigation history. Keep the active
    // language so the creation page renders in the same language. Only
    // known language codes are propagated (normalized via
    // primaryLanguageTag), and assign() is used instead of a location.href
    // assignment (a pattern flagged as XSS-prone).
    const url = new URL('/msg', window.location.origin);
    const normalizedLang = primaryLanguageTag(new URL(window.location).searchParams.get('lang'));
    if (isValidLanguage(normalizedLang)) {
        url.searchParams.set('lang', normalizedLang);
    }
    window.location.assign(url.toString());
});

// Validate and construct secret URL from token
function validateSecretUrl(token) {
    // Validate token format
    if (!token || typeof token !== 'string' || !/^[A-Za-z0-9_\-\.]+$/.test(token)) {
        console.error('Invalid token format');
        showMsg(translate('invalid_token', 'Invalid or missing token'));
        return null;
    }

    // Properly encode URL parameters
    const url = new URL('/secret', window.location.origin);
    url.searchParams.set('token', token);
    return url.toString();
}

// Fetch and display the secret message
async function showSecret() {
    if (revealRequest) {
        return;
    }
    const request = new window.AbortController();
    revealRequest = request;
    await whenLanguageReady();
    if (request.signal.aborted) {
        return;
    }

    const params = (new URL(window.location)).searchParams;
    const url = validateSecretUrl(params.get('token'));
    if (!url) {
        return;
    }

    try {
        const response = await fetch(url, { signal: request.signal });
        if (!response.ok) {
            throw new Error('Unable to retrieve the message');
        }
        const data = await response.json();
        if (request.signal.aborted) {
            return;
        }
        showMsg(data.msg);

        const filetoken = params.get('filetoken');
        if (filetoken) {
            await getSecret(filetoken, params.get('filename'), request.signal);
        }
    } catch {
        if (!request.signal.aborted) {
            showMsg(translate('message_already_deleted', 'Message was already deleted :('));
        }
    }
}

function showMsg(msg) {
    $('#textarea1').value = msg;
    slider.value = 0;
    $('.slidecontainer').classList.add('hidden');
    $('.input-field').classList.remove('hidden');
    $('.button').classList.remove('hidden');
}

// Fetch the secret file and trigger download.
async function getSecret(token, name, signal) {
    const url = validateSecretUrl(token);
    if (!url) {
        return;
    }

    try {
        const response = await fetch(url, { signal });
        if (!response.ok) {
            return;
        }
        const data = await response.json();
        if (!signal.aborted) {
            saveData(data.msg, name);
        }
    } catch {
        // Keep the message visible if an attachment cannot be retrieved.
    }
}

var saveData = (function () {
    const a = document.createElement("a");
    document.body.appendChild(a);
    a.style.display = "none";
    return function (data, fileName) {
        const blob = b64toBlob([data], "application/octet-stream")
        const url = window.URL.createObjectURL(blob);
        a.href = url;
        a.download = fileName;
        a.click();
        window.URL.revokeObjectURL(url);
        a.removeAttribute('href');
        a.removeAttribute('download');
    };
}());

// Convert base64 string to Blob
function b64toBlob(b64Data, contentType, sliceSize) {
    sliceSize = sliceSize || 512;

    const byteCharacters = atob(b64Data);
    const byteArrays = [];

    for (let offset = 0; offset < byteCharacters.length; offset += sliceSize) {
        const slice = byteCharacters.slice(offset, offset + sliceSize);

        // Use Uint8Array directly without intermediate Array to avoid object injection
        const byteArray = new Uint8Array(slice.length);
        for (let i = 0; i < slice.length; i++) {
            byteArray[i] = slice.charCodeAt(i);
        }

        byteArrays.push(byteArray);
    }

    return new Blob(byteArrays, {type: contentType});
}
