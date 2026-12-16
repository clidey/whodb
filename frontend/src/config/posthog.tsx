/*
 * Copyright 2026 Clidey, Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import {getEdition} from './edition';
import {ANALYTICS_EVENTS} from './analytics-events';
import {sanitizeAnalyticsProperties, type AnalyticsRuntimeContext} from './analytics-sanitize';

type ConsentState = 'granted' | 'denied' | 'unknown';
type Purpose = 'product' | 'diagnostics';
type Receipt = {version: 2; purpose: Purpose; grantedAt: number; id: string};

/** Legacy grants could be automatic. Only an explicit versioned choice authorises reporting. */
export const CONSENT_STORAGE_KEY = 'whodb.analytics.consent';
const keys = {product: CONSENT_STORAGE_KEY, diagnostics: 'whodb.analytics.diagnostics'};
const denied = new Set<Purpose>();
const requests = new Map<Purpose, AbortController>();
const listeners = new Set<() => void>();

const isDesktopApp = () => (
    typeof window !== 'undefined' &&
    (!!(window as any).go?.main?.App || !!(window as any).go?.common?.App)
);

const configuredDeploymentName = import.meta.env.VITE_POSTHOG_DEPLOYMENT?.trim();

let deploymentName: string | null = configuredDeploymentName?.length ? configuredDeploymentName : null;
let mobileAppPlatform: MobileAppPlatform | null = null;

/** Operating system of a native mobile app that hosts this web UI in a web view. */
export type MobileAppPlatform = 'ios' | 'android';

const runtimeAppType = () => isDesktopApp() ? 'desktop' : mobileAppPlatform ? 'mobile' : 'web';
const runtimePlatform = () => isDesktopApp() ? 'wails' : mobileAppPlatform ?? 'browser';
let remoteAnalyticsHostAllowlist: readonly string[] | null = null;

const posthogKey = "phc_sX6xWXFJLfbdT2E79kXedGXYAj7Ex5kWcVbMDGeAbNBj";
// Keep clearing storage from the retired SDK after the ingestion project changes.
const legacyStorageKey = 'ph_phc_hbXcCoPTdxm5ADL8PmLSYTIUvS6oRWFM2JAK8SMbfnH_posthog';
const apiHost = "https://z.clidey.com";
const getEnvEnvironment = () => import.meta.env.MODE ?? 'development';
const getBuildEdition = () => getEdition();
const isE2ETest = () => import.meta.env.VITE_E2E_TEST === 'true';
const remoteAnalyticsEnabled = () => import.meta.env.VITE_POSTHOG_ENABLED === 'true';
const localHostPattern = /^(localhost|127(?:\.\d{1,3}){3}|0\.0\.0\.0|\[?::1\]?|.+\.local)$/i;
const privateHostPattern = /^(10(?:\.\d{1,3}){3}|192\.168(?:\.\d{1,3}){2}|172\.(?:1[6-9]|2\d|3[01])(?:\.\d{1,3}){2})$/;

const isLocalAnalyticsHost = () => {
    if (typeof window === 'undefined') {
        return true;
    }
    const hostname = window.location.hostname;
    return localHostPattern.test(hostname) || privateHostPattern.test(hostname);
};

/**
 * Restricts remote analytics to the given public hostnames. Call at boot when
 * one build serves several hosts and only some of them should report events.
 * Passing null restores the default (any non-local host).
 */
export const setRemoteAnalyticsHostAllowlist = (hosts: readonly string[] | null): void => {
    remoteAnalyticsHostAllowlist = hosts;
};

/** Reports whether events may be sent to the remote PostHog instance in this runtime. */
export const remoteAnalyticsAllowed = () => {
    if (typeof navigator !== 'undefined' && (navigator.doNotTrack === '1' ||
        (navigator as Navigator & {globalPrivacyControl?: boolean}).globalPrivacyControl)) {
        return false;
    }
    if (isE2ETest() || !remoteAnalyticsEnabled()) {
        return false;
    }
    if (getEnvEnvironment() !== 'production' || isLocalAnalyticsHost()) {
        return false;
    }
    if (remoteAnalyticsHostAllowlist === null) {
        return true;
    }
    const hostname = typeof window === 'undefined' ? '' : window.location.hostname.toLowerCase();
    return remoteAnalyticsHostAllowlist.some((allowed) => allowed.toLowerCase() === hostname);
};

const analyticsRuntimeContext = (): AnalyticsRuntimeContext => ({
    buildEdition: getBuildEdition(),
    buildEnvironment: getEnvEnvironment(),
    appType: runtimeAppType(),
    platform: runtimePlatform(),
    appVersion: __APP_VERSION__,
    deployment: deploymentName,
});

/** A disabled build cannot accept a new grant. E2E only exercises local choices. */
export const analyticsChoiceAvailable = () => remoteAnalyticsAllowed() || isE2ETest();

function readChoice(purpose: Purpose): Receipt | 'denied' | null {
    if (denied.has(purpose)) return 'denied';
    try {
        const raw = window.localStorage.getItem(keys[purpose]);
        if (raw === 'denied') return 'denied';
        if (!raw || raw === 'granted') return null;
        const receipt = JSON.parse(raw);
        if (receipt?.version === 2 && receipt.purpose === purpose &&
            Number.isSafeInteger(receipt.grantedAt) && receipt.grantedAt > 0 &&
            typeof receipt.id === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(receipt.id)) {
            return receipt;
        }
    } catch {
        // Storage can be unavailable or contain an older format.
    }
    return null;
}

/** Return the current choice without creating a client or an identifier. */
export function getStoredConsentState(purpose: Purpose = 'product'): ConsentState {
    const choice = readChoice(purpose);
    if (choice === 'denied') return 'denied';
    return choice && analyticsChoiceAvailable() ? 'granted' : 'unknown';
}

function invalidate(purpose: Purpose) {
    requests.get(purpose)?.abort();
    requests.delete(purpose);
    for (const listener of listeners) listener();
}

/** Subscribe to changes in this tab and other tabs. */
export function onConsentChange(listener: () => void): () => void {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
}

if (typeof window !== 'undefined') {
    window.addEventListener('storage', event => {
        for (const purpose of ['product', 'diagnostics'] as const) {
            if (event.key === null || event.key === keys[purpose]) {
                denied.delete(purpose);
                invalidate(purpose);
            }
        }
    });
}

/** Record an explicit choice. Refusal takes effect even when storage fails. */
export function setAnalyticsChoice(purpose: Purpose, allowed: boolean): void {
    if (allowed && !analyticsChoiceAvailable()) return;
    denied.add(purpose);
    try {
        if (allowed) {
            const receipt: Receipt = {version: 2, purpose, grantedAt: Date.now(), id: crypto.randomUUID()};
            window.localStorage.setItem(keys[purpose], JSON.stringify(receipt));
            denied.delete(purpose);
        } else {
            window.localStorage.setItem(keys[purpose], 'denied');
        }
    } catch {
        // If a storage quota prevented overwriting a grant, try removing it.
        try {
            window.localStorage.removeItem(keys[purpose]);
        } catch {
            // This tab still refuses, even if storage is completely unavailable.
        }
    }
    invalidate(purpose);
}

/** Forget optional grants on sign-out without undoing a refusal. */
export function clearAnalyticsGrants(): void {
    for (const purpose of ['product', 'diagnostics'] as const) {
        if (readChoice(purpose) === 'denied') continue;
        try {
            window.localStorage.removeItem(keys[purpose]);
        } catch {
            denied.add(purpose);
        }
        invalidate(purpose);
    }
}

/** Clean obsolete WhoDB identifiers without starting the old automatic SDK. */
export function initializeAnalytics(): void {
    try {
        window.localStorage.removeItem(legacyStorageKey);
        window.localStorage.removeItem('whodb.analytics.distinct_id');
        window.sessionStorage.removeItem('whodb.analytics.session_replay_sampled');
        if (window.localStorage.getItem(CONSENT_STORAGE_KEY) === 'granted') {
            window.localStorage.removeItem(CONSENT_STORAGE_KEY);
        }
    } catch {
        // An unreadable choice is never treated as permission.
    }
    try {
        const expire = legacyStorageKey + '=; Max-Age=0; Path=/';
        document.cookie = expire;
        if (window.location.hostname.endsWith('.whodb.com')) document.cookie = expire + '; Domain=whodb.com';
    } catch {
        // Cookie access may be blocked.
    }
    if (isDesktopApp()) void trackFrontendEvent(ANALYTICS_EVENTS.DESKTOP_APP_LAUNCHED);
}

// Explicit capture avoids automatic page URLs, DOM events, cookies, replay, flags
// and persisted SDK queues. No fallback host, redirects or retries after withdrawal.
async function send(purpose: Purpose, event: string, properties?: Record<string, unknown>) {
    if (!analyticsChoiceAvailable()) return;
    const receipt = readChoice(purpose);
    if (!receipt || receipt === 'denied') return;
    const safe = sanitizeAnalyticsProperties(properties, analyticsRuntimeContext());
    if (isE2ETest()) {
        const debug = window as typeof window & {__WHODB_ANALYTICS_DEBUG__?: unknown[]};
        (debug.__WHODB_ANALYTICS_DEBUG__ ??= []).push({kind: 'event', name: event, properties: safe});
        return;
    }
    const controller = requests.get(purpose) ?? new AbortController();
    requests.set(purpose, controller);
    try {
        await fetch(apiHost + '/i/v0/e/', {
            method: 'POST', credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer',
            signal: controller.signal, headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({
                api_key: posthogKey, event, distinct_id: receipt.id,
                properties: {...safe, $geoip_disable: true, $process_person_profile: false},
            }),
        });
    } catch {
        // A blocked relay or withdrawal must never interrupt the application.
    }
}

const events = new Set<string>(Object.values(ANALYTICS_EVENTS));

/** Register the fixed product event names supplied by an extension at startup. */
export function registerAnalyticsEvents(names: readonly string[]): void {
    for (const name of names) events.add(name);
}

/** Emit an explicitly registered event only under a current product choice. */
export async function trackFrontendEvent(event: string, properties?: Record<string, unknown>) {
    if (events.has(event)) await send('product', event, properties);
}

/** Report a fixed error class only under a separate diagnostics choice. */
export async function captureException(error: unknown, _properties?: Record<string, unknown>) {
    const kind = error instanceof Error && ['TypeError','ReferenceError','RangeError','SyntaxError'].includes(error.name)
        ? error.name : 'Error';
    await send('diagnostics', 'ui.client_failed', {error_code: 'internal_error', error_type: kind});
}

/** Set the deployment label for an approved host. */
export const setDeploymentName = (name: string) => {
    deploymentName = name;
};

/**
 * Marks this page as running inside a native mobile app's web view, so events carry
 * that platform. Call at boot, before analytics initializes.
 */
export const setMobileAppPlatform = (platform: MobileAppPlatform | null) => {
    mobileAppPlatform = platform;
};
