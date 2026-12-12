/**
 * Secret Message Retrieval Interface
 * 
 * Provides a deliberate reveal action for retrieving one-time secret messages
 * from the /secret/redeem API endpoint. Supports both text messages and file downloads
 * with automatic base64 decoding. All event handlers are CSP-compliant.
 */

import { $, copyField, isValidLanguage, primaryLanguageTag, setupLanguage, whenLanguageReady } from './utils.js';

// Initialize language manager on DOMContentLoaded
document.addEventListener('DOMContentLoaded', function() {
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

const revealButton = $('#reveal-message');
const revealPanel = $('#reveal-panel');
const clearButton = $('#clear-message');
const newMessageButton = $('.encrypt[name="newMsg"]');
const copyButton = $('.clipboard');
const actions = $('.button');
let revealRequest;
let activeStatus;

const messageCopied = $('#message-copied');
const messageCopyHelp = $('#message-copy-fallback');

copyButton.addEventListener('click', async () => {
    const field = $('#textarea1');
    const value = field.value;
    if (!value) {
        return;
    }
    const success = await copyField(field);
    if (field.value !== value) {
        return;
    }

    messageCopied.hidden = !success;
    messageCopyHelp.hidden = success;
    if (success) {
        copyButton.focus();
    } else {
        field.focus();
        field.select();
    }
});

function clearMessage() {
    pendingLink = null;
    revealRequest?.abort();
    activeStatus?.classList.add('hidden');
    activeStatus = undefined;
    $('#textarea1').value = '';
    messageCopied.hidden = true;
    messageCopyHelp.hidden = true;
    $('.input-field').classList.add('hidden');
    copyButton.classList.add('hidden');
    clearButton.classList.add('hidden');
    revealPanel.classList.add('hidden');
    actions.classList.remove('hidden');
    revealButton.disabled = true;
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
    revealButton.disabled = false;
    revealPanel.classList.remove('hidden');
    actions.classList.add('hidden');
    copyButton.classList.remove('hidden');
    clearButton.classList.remove('hidden');
});

revealButton.addEventListener('click', event => {
    if (event.isTrusted) {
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
    let response;
    try {
        response = await fetch('/secret/redeem', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ token }),
            cache: 'no-store',
            redirect: 'error',
            signal
        });
    } catch {
        // The request never completed: report a connection failure, not
        // a server-side one. Details stay out of the UI and logs.
        return { network: true };
    }
    if (!response.ok) {
        return { status: response.status };
    }
    let body;
    try {
        body = await response.text();
    } catch {
        // Headers arrived but the transfer stopped mid-body: the service
        // never delivered a complete response.
        return { network: true };
    }
    try {
        const data = JSON.parse(body);
        if (typeof data?.msg === 'string') {
            return { msg: data.msg };
        }
    } catch {
        // A malformed body is a service failure, not a lost connection.
    }
    return {};
}

function showStatus(selector) {
    activeStatus = $(selector);
    activeStatus.classList.remove('hidden');
    return activeStatus;
}

function showRevealError(result) {
    revealPanel.classList.add('hidden');
    copyButton.classList.add('hidden');
    clearButton.classList.add('hidden');
    actions.classList.remove('hidden');
    // Any HTTP status we do not recognise is a service-side failure; the
    // connectivity message is reserved for a request that never completed.
    let selector = '#reveal-service-error';
    if (result.status === 400 || result.status === 404) {
        selector = '#message-unavailable';
    } else if (result.status === 429) {
        selector = '#reveal-rate-limited';
    } else if (result.network) {
        selector = '#reveal-network-error';
    }
    showStatus(selector).focus();
}

// Consume the captured credentials once, after the deliberate reveal.
async function showSecret() {
    if (revealButton.disabled) {
        return;
    }
    // A retry must not leave the previous attempt's notice on screen.
    activeStatus?.classList.add('hidden');
    activeStatus = undefined;
    revealButton.disabled = true;
    const request = new window.AbortController();
    revealRequest = request;
    const link = pendingLink;
    pendingLink = null;
    const signal = request.signal;

    const result = link ? await redeem(link.token, signal) : { status: 404 };
    if (signal.aborted) {
        return;
    }
    if (result.msg === undefined) {
        await whenLanguageReady();
        if (signal.aborted) {
            return;
        }
        if (result.status === 429) {
            // The rate limiter rejects before the token is consumed: keep
            // the captured link and let the recipient try again once the
            // window has passed.
            pendingLink = link;
            revealButton.disabled = false;
            revealPanel.classList.remove('hidden');
            copyButton.classList.add('hidden');
            actions.classList.add('hidden');
            clearButton.classList.remove('hidden');
            showStatus('#reveal-rate-limited').focus();
            return;
        }
        showRevealError(result);
        return;
    }
    showMsg(result.msg);

    if (link.filetoken) {
        const attachment = await redeem(link.filetoken, signal);
        if (signal.aborted) {
            return;
        }
        try {
            if (attachment.msg !== undefined) {
                saveData(attachment.msg, link.filename);
                return;
            }
        } catch {
            // Invalid file data produces the same notice as a failed download.
        }
        // Announce in the active language: a switch may still be applying.
        await whenLanguageReady();
        if (!signal.aborted) {
            showStatus('#attachment-unavailable');
        }
    }
}

function showMsg(msg) {
    $('#textarea1').value = msg;
    revealPanel.classList.add('hidden');
    $('.input-field').classList.remove('hidden');
    copyButton.classList.remove('hidden');
    actions.classList.remove('hidden');
    $('#textarea1').focus();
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
