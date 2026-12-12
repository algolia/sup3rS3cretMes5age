/**
 * Secret Message Retrieval Interface
 * 
 * Provides slider-based confirmation UI for retrieving one-time secret messages
 * from the /secret/redeem API endpoint. Supports both text messages and file downloads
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

const linkFields = ['token', 'filetoken', 'filename'];
let pendingLink = captureLink();

function captureLink() {
    const url = new URL(window.location);
    const fragment = new URLSearchParams(url.hash.slice(1));
    const query = parseLink(url.searchParams);
    const hash = parseLink(fragment);

    if (query || hash) {
        for (const field of linkFields) {
            url.searchParams.delete(field);
        }
        if (hash) {
            url.hash = '';
        }
        try {
            window.history.replaceState(null, '', url);
        } catch {
            // Leave the secret unread if the address cannot be cleaned.
            return null;
        }
    }

    if (query && hash && linkFields.some(field => query.values.get(field) !== hash.values.get(field))) {
        return null;
    }
    if (query?.ambiguous || hash?.ambiguous) {
        return null;
    }

    const values = (query ?? hash)?.values;
    const token = values?.get('token');
    const filetoken = values?.get('filetoken');
    const tokenFormat = /^[A-Za-z0-9_.-]+$/;
    if (!token || !tokenFormat.test(token) || (filetoken && !tokenFormat.test(filetoken))) {
        return null;
    }
    return { token, filetoken, filename: values.get('filename') ?? '' };
}

function parseLink(params) {
    const values = new Map();
    let ambiguous = false;
    for (const field of linkFields) {
        const matching = params.getAll(field);
        if (matching.length > 0) {
            values.set(field, matching[0]);
            ambiguous ||= matching.length > 1;
        }
    }
    return values.size > 0 ? { values, ambiguous } : null;
}

const slider = $('#myRange');
const clearButton = $('#clear-message');
const newMessageButton = $('.encrypt[name="newMsg"]');
let revealRequest;

function clearMessage() {
    pendingLink = null;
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
window.addEventListener('pagehide', clearMessage);
window.addEventListener('pageshow', event => {
    if (event.persisted) {
        clearMessage();
    }
});

// A new fragment can arrive as a same-document navigation after cleanup.
window.addEventListener('hashchange', () => {
    const fragment = new URLSearchParams(window.location.hash.slice(1));
    if (!linkFields.some(field => fragment.has(field))) {
        return;
    }

    clearMessage();
    revealRequest = undefined;
    pendingLink = captureLink();
    slider.disabled = false;
    $('.slidecontainer').classList.remove('hidden');
    $('.button').classList.add('hidden');
    $('.clipboard').classList.remove('hidden');
    clearButton.classList.remove('hidden');
});

// Slider input handler
slider.addEventListener('input', event => {
    if (event.isTrusted && slider.value === '100') {
        showSecret();
    }
});

// New message button handler
newMessageButton.addEventListener('click', async function() {
    // Ensure the language manifest has been loaded so isValidLanguage() is accurate.
    await whenLanguageReady();

    // Carry only the active locale into the composer.
    const url = new URL('/msg', window.location.origin);
    const normalizedLang = primaryLanguageTag(new URL(window.location).searchParams.get('lang'));
    if (isValidLanguage(normalizedLang)) {
        url.searchParams.set('lang', normalizedLang);
    }
    window.location.assign(url.toString());
});

async function redeem(token, signal) {
    const response = await fetch('/secret/redeem', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token }),
        cache: 'no-store',
        redirect: 'error',
        signal
    });
    if (!response.ok) {
        throw new Error('Unable to retrieve the secret');
    }
    const data = await response.json();
    if (typeof data.msg !== 'string') {
        throw new Error('Invalid secret response');
    }
    return data.msg;
}

// Consume the captured credentials once, after the deliberate reveal.
async function showSecret() {
    if (slider.disabled) {
        return;
    }
    slider.disabled = true;
    const request = new window.AbortController();
    revealRequest = request;
    const link = pendingLink;
    pendingLink = null;
    const signal = request.signal;

    if (!link) {
        await whenLanguageReady();
        if (!signal.aborted) {
            showMsg(translate('invalid_token', 'Invalid or missing token'));
        }
        return;
    }

    let message;
    try {
        message = await redeem(link.token, signal);
    } catch {
        await whenLanguageReady();
        if (!signal.aborted) {
            showMsg(translate('message_already_deleted', 'Message was already deleted :('));
        }
        return;
    }
    if (signal.aborted) {
        return;
    }
    showMsg(message);

    if (link.filetoken) {
        try {
            const attachment = await redeem(link.filetoken, signal);
            if (!signal.aborted) {
                saveData(attachment, link.filename);
            }
        } catch {
            // Keep the message visible if an attachment cannot be retrieved.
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
