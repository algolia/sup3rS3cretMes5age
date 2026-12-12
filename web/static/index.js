/**
 * Secret Message Creation Interface
 *
 * Processes message creation requests with optional file uploads and custom TTL.
 * Submits data to /secret API endpoint and returns a shareable one-time link.
 * All event handlers are CSP-compliant.
 */

import { $, $$, setupLanguage, translate } from './utils.js';

// CSS manipulation helper
function setStyles(element, styles) {
  Object.assign(element.style, styles);
}

// Form submission handler
document.addEventListener('DOMContentLoaded', function() {
  // Initialize clipboard functionality
  new ClipboardJS('.btn');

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
  let maxFileBytes = 0;
  let submissionError = '';
  let creationRequest;

  function attachmentExceedsLimit() {
    return maxFileBytes > 0 && fileInput.files[0]?.size > maxFileBytes;
  }

  // File sizes scale to human units (B, KB, MB, GB, TB); the number keeps
  // the page's locale formatting (grouping, decimal separator) and the
  // unit symbols come from the locale files.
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
    return number + ' ' + translate(sizeUnits[unit][0], sizeUnits[unit][1]);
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

  function setLinkReady(ready) {
    const visible = { opacity: '1', pointerEvents: 'auto', visibility: 'visible' };
    const hidden = { opacity: '0', pointerEvents: 'none', visibility: 'hidden' };
    const reset = { opacity: '', pointerEvents: '', visibility: '' };
    setStyles($('.success-encrypted'), ready ? visible : reset);
    $$('.container > h1, .container > p.subtitle, #secretform').forEach(element =>
      setStyles(element, ready ? hidden : reset)
    );
  }

  function setSubmitting(submitting) {
    fields.disabled = submitting;
    createStatus.hidden = !submitting;
  }

  function clearComposer() {
    creationRequest?.abort();
    creationRequest = undefined;
    setSubmitting(false);
    resetDraft();
    $('#url').value = '';
    setLinkReady(false);
  }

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
  document.addEventListener('translations-applied', updateUploadFeedback);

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
      const data = await response.json();

      if (request.signal.aborted) {
        return;
      }
      resetDraft();
      const fragment = await useFragmentLinks;
      if (!request.signal.aborted) {
        showURL(data.token, data.filetoken, data.filename, fragment);
        setLinkReady(true);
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

function showURL(token, filetoken, filename, fragment) {
  const delimiter = fragment ? '#' : '?';
  const tokenParam = 'token=' + encodeURIComponent(token);
  const fileParams = filetoken
    ? '&filetoken=' + encodeURIComponent(filetoken) + '&filename=' + encodeURIComponent(filename)
    : '';
  $('#url').value = `${window.location.origin}/getmsg${delimiter}${tokenParam}${fileParams}`;
}
