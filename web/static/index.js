/**
 * Secret Message Creation Interface
 *
 * Processes message creation requests with optional file uploads and custom TTL.
 * Submits data to /secret API endpoint and returns a shareable one-time link.
 * All event handlers are CSP-compliant.
 */

import { $, $$, setupLanguage, translate, copyField } from './utils.js';

document.addEventListener('DOMContentLoaded', function() {
  setupLanguage();

  const form = $("#secretform");
  const fileInput = $("#file-input");
  const fileNameSpan = $('.file-name');
  const noFileLabel = fileNameSpan.textContent;
  const fileSize = $('#file-size');
  const createError = $('#create-error');
  const fields = $('.composer-fields');
  const removeFile = $('#file-remove');
  const createStatus = $('#create-status');
  const composerHeading = $$('.container > h1, .container > p.subtitle');
  const ready = $('.success-encrypted');
  const link = $('#url');
  const toggleLink = $('#toggle-link');
  const expiry = $('#link-expiry');
  const copy = $('.clipboard');
  const copied = $('#copy-complete');
  const copyHelp = $('#copy-fallback');
  let maxFileBytes = 0;
  let submissionError = '';
  let creationRequest;
  let expiresAt;

  function attachmentExceedsLimit() {
    return maxFileBytes > 0 && fileInput.files[0]?.size > maxFileBytes;
  }

  // File sizes scale to human units (B, KB, MB, GB, TB); the number keeps
  // the page's locale formatting (grouping, decimal separator) and the
  // unit symbols come from the locale files. Right-to-left pages wrap the
  // Latin number and unit in an isolate so the unit stays after the number.
  const sizeUnits = [
    ['size_unit_b', 'B'], ['size_unit_kb', 'KB'], ['size_unit_mb', 'MB'],
    ['size_unit_gb', 'GB'], ['size_unit_tb', 'TB']
  ];
  function formatFileSize(bytes) {
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < sizeUnits.length - 1) {
      value /= 1024;
      unit += 1;
    }
    const number = new window.Intl.NumberFormat(document.documentElement.lang, {
      maximumFractionDigits: 1
    }).format(value);
    const size = number + ' ' + translate(sizeUnits[unit][0], sizeUnits[unit][1]);
    return document.documentElement.dir === 'rtl' ? '\u2066' + size + '\u2069' : size;
  }

  function updateUploadFeedback() {
    const selectedFile = fileInput.files[0];
    const oversized = attachmentExceedsLimit();

    fileSize.hidden = !selectedFile && !maxFileBytes;
    const size = selectedFile
      ? translate('attachment_size', 'File size: {size}').replace('{size}', formatFileSize(selectedFile.size))
      : '';
    const limit = maxFileBytes
      ? translate('attachment_limit', 'Maximum file size: {size}').replace('{size}', formatFileSize(maxFileBytes))
      : '';
    fileSize.textContent = [size, limit].filter(Boolean).join(' · ');

    let error = submissionError;
    if (oversized || submissionError === 'attachment_too_large') {
      error = translate('attachment_too_large', 'The file is too large. Choose a smaller file and try again.');
    } else if (submissionError === 'error_creating') {
      error = translate('error_creating', 'An error occurred while creating the secret message.');
    }
    createError.hidden = !error;
    createError.textContent = error;
    fileInput.setAttribute('aria-invalid', String(oversized || submissionError === 'attachment_too_large'));
  }

  function updateFileSelection() {
    const selectedFile = fileInput.files[0];
    fileNameSpan.textContent = selectedFile?.name ?? translate('no_file_chosen', noFileLabel);
    fileNameSpan.classList.toggle('has-file', Boolean(selectedFile));
    removeFile.hidden = !selectedFile;
    submissionError = '';
    updateUploadFeedback();
  }

  function resetDraft() {
    form.reset();
    updateFileSelection();
  }

  function renderExpiry() {
    const time = expiresAt
      ? new window.Intl.DateTimeFormat(document.documentElement.lang, {
        dateStyle: 'medium', timeStyle: 'short'
      }).format(expiresAt)
      : '';
    expiry.textContent = time
      ? translate('expires_at', 'Expires {time}').replace('{time}', time)
      : '';
    if (expiresAt) {
      expiry.dateTime = new Date(expiresAt).toISOString();
    } else {
      expiry.removeAttribute('datetime');
    }
  }

  function setLinkReady(isReady) {
    ready.hidden = !isReady;
    form.hidden = isReady;
    composerHeading.forEach(element => { element.hidden = isReady; });
  }

  function setSubmitting(submitting) {
    fields.disabled = submitting;
    createStatus.hidden = !submitting;
  }

  function updateToggleLabel() {
    if (!toggleLink) return;
    const label = link.type === 'password'
      ? translate('show_link', 'Show link')
      : translate('hide_link', 'Hide link');
    toggleLink.setAttribute('aria-label', label);
    toggleLink.title = label;
  }

  function setLinkVisible(visible) {
    link.type = visible ? 'text' : 'password';
    updateToggleLabel();
  }

  if (toggleLink) {
    updateToggleLabel();
    toggleLink.hidden = false;
    toggleLink.addEventListener('click', () => {
      setLinkVisible(link.type === 'password');
      copyHelp.hidden = true;
    });
  }

  function clearComposer() {
    creationRequest?.abort();
    creationRequest = undefined;
    setSubmitting(false);
    resetDraft();
    setLinkVisible(false);
    link.value = '';
    expiresAt = undefined;
    renderExpiry();
    copied.hidden = true;
    copyHelp.hidden = true;
    setLinkReady(false);
  }

  copy.addEventListener('click', async () => {
    const value = link.value;
    if (!value) {
      return;
    }
    const success = await copyField(link);
    if (link.value !== value) {
      return;
    }

    copied.hidden = !success;
    copyHelp.hidden = success;
    if (success) {
      setLinkVisible(false);
      copy.focus();
    } else {
      setLinkVisible(true);
      link.focus();
      link.select();
    }
  });
  $('#create-another').addEventListener('click', () => {
    clearComposer();
    $('#textarea1').focus();
  });
  fileInput.addEventListener('change', updateFileSelection);
  removeFile.addEventListener('click', () => {
    fileInput.value = '';
    updateFileSelection();
    fileInput.focus();
  });
  window.addEventListener('pagehide', clearComposer);
  window.addEventListener('pageshow', event => {
    if (event.persisted) {
      clearComposer();
    }
  });
  document.addEventListener('translations-applied', () => {
    updateToggleLabel();
    updateUploadFeedback();
    renderExpiry();
  });

  const configController = new window.AbortController();
  const configTimeout = window.setTimeout(() => configController.abort(), 3000);
  const useFragmentLinks = fetch('/config', {
    cache: 'no-store',
    signal: configController.signal
  })
    .then(response => response.ok ? response.json() : null)
    .then(config => {
      if (Number.isSafeInteger(config?.maxFileBytes) && config.maxFileBytes > 0) {
        maxFileBytes = config.maxFileBytes;
        updateUploadFeedback();
      }
      return config?.fragmentLinks === true;
    })
    .catch(() => false)
    .finally(() => window.clearTimeout(configTimeout));

  form.addEventListener('submit', async function(e) {
    e.preventDefault();
    if (creationRequest) {
      return;
    }

    submissionError = '';
    updateUploadFeedback();
    if (attachmentExceedsLimit()) {
      fileInput.focus();
      return;
    }

    const body = new FormData(form);
    const ttlHours = Number.parseInt(body.get('ttl'), 10);
    setSubmitting(true);
    const request = new window.AbortController();
    creationRequest = request;
    try {
      const response = await fetch('/secret', {
        method: 'POST', body, signal: request.signal
      });
      if (request.signal.aborted) {
        return;
      }
      if (!response.ok) {
        submissionError = response.status === 413 ? 'attachment_too_large' : 'error_creating';
        updateUploadFeedback();
        return;
      }
      // The token is minted only once the server has received the whole
      // body, so measure the expiry from the response rather than the
      // submit click; a slow upload would otherwise show it too early.
      const respondedAt = Date.now();
      const data = await response.json();

      if (request.signal.aborted) {
        return;
      }
      resetDraft();
      const fragment = await useFragmentLinks;
      if (!request.signal.aborted) {
        link.value = shareURL(data.token, data.filetoken, data.filename, fragment);
        expiresAt = respondedAt + ttlHours * 3_600_000;
        renderExpiry();
        setLinkReady(true);
        $('#link-ready').focus();
      }
    } catch {
      if (!request.signal.aborted) {
        submissionError = 'error_creating';
        updateUploadFeedback();
      }
    } finally {
      if (creationRequest === request) {
        creationRequest = undefined;
        setSubmitting(false);
      }
    }
  });
});

function shareURL(token, filetoken, filename, fragment) {
  const delimiter = fragment ? '#' : '?';
  const tokenParam = 'token=' + encodeURIComponent(token);
  const fileParams = filetoken
    ? '&filetoken=' + encodeURIComponent(filetoken) + '&filename=' + encodeURIComponent(filename)
    : '';
  return `${window.location.origin}/getmsg${delimiter}${tokenParam}${fileParams}`;
}
