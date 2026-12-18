import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import vm from 'node:vm';
import { randomUUID } from 'node:crypto';
import ts from '@typescript/typescript6';

async function harness({ consent, host = 'app.example.test', enabled = true, e2e = false } = {}) {
    const captured = [];
    const storage = new Map();
    if (consent) storage.set('whodb.analytics.consent', consent);
    const listeners = {};
    const browserStorage = {
        getItem: key => storage.get(key) ?? null,
        setItem: (key, value) => storage.set(key, value),
        removeItem: key => storage.delete(key),
    };
    const context = vm.createContext({
        AbortController, crypto: { randomUUID },
        fetch: async (url, { body, ...options }) => {
            const { api_key, ...event } = JSON.parse(body);
            assert.ok(api_key);
            captured.push({ url, options, ...event });
        },
        window: {
            location: { hostname: host }, localStorage: browserStorage, sessionStorage: browserStorage,
            addEventListener: (name, listener) => { listeners[name] = listener; },
        },
        __APP_VERSION__: '1.2.3',
    });
    const modules = new Map();
    async function synthetic(id, exports) {
        if (!modules.has(id)) {
            const module = new vm.SyntheticModule(Object.keys(exports), function () {
                for (const [key, value] of Object.entries(exports)) this.setExport(key, value);
            }, { context, identifier: id });
            modules.set(id, module);
            await module.link(() => {});
            await module.evaluate();
        }
        return modules.get(id);
    }
    async function load(name) {
        if (modules.has(name)) return modules.get(name);
        const extension = name === 'posthog' ? 'tsx' : 'ts';
        const source = readFileSync(new URL(`../src/config/${name}.${extension}`, import.meta.url), 'utf8');
        const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } });
        const module = new vm.SourceTextModule(outputText, {
            context,
            identifier: name,
            initializeImportMeta(meta) { meta.env = { MODE: 'production', VITE_POSTHOG_ENABLED: String(enabled), VITE_E2E_TEST: String(e2e), VITE_POSTHOG_DEPLOYMENT: 'test-deployment' }; },
        });
        modules.set(name, module);
        await module.link(specifier => {
            if (specifier === './features') return synthetic(specifier, { featureFlags: { sampleDatabaseTour: false } });
            if (specifier === './edition') return synthetic(specifier, { getEdition: () => 'ce' });
            return load(specifier.replace('./', ''));
        });
        return module;
    }
    const module = await load('posthog');
    await module.evaluate();
    return { api: module.namespace, captured, storage, context, listeners };
}

const product = 'whodb.analytics.consent';
const diagnostics = 'whodb.analytics.diagnostics';

async function emitBoth(h) {
    await h.api.trackFrontendEvent('ui.screen_viewed', {
        section: 'sources', sql: 'SELECT private', email: 'private@example.com', route: '/private/project',
        source: 'cli', build_edition: 'ce', client_type: 'sdk', action: { private: 1 },
    });
    await h.api.captureException(vm.runInContext('new TypeError("private info")', h.context), {page: '/private'});
}

test('no implicit grant or identifier on upgrade, even on the production host', async () => {
    for (const consent of [undefined, 'granted', 'denied', '{', '{"version":2}', '{"version":1}']) {
        const h = await harness({consent});
        const oldKey = readFileSync(new URL('../src/config/posthog.tsx', import.meta.url), 'utf8')
            .match(/const legacyStorageKey = '(ph_phc_\w+_posthog)'/)[1];
        h.storage.set(oldKey, 'legacy');
        h.storage.set('whodb.analytics.distinct_id', 'legacy');
        h.api.initializeAnalytics();
        await emitBoth(h);
        assert.equal(h.api.getStoredConsentState(), consent === 'denied' ? 'denied' : 'unknown');
        assert.equal(h.captured.length, 0);
        assert.equal(h.storage.has('whodb.analytics.distinct_id'), false);
        assert.equal(h.storage.has(oldKey), false);
        assert.equal(h.storage.has(diagnostics), false);
        if (consent === 'granted') assert.equal(h.storage.has(product), false);
    }
});

test('separate opt-ins use distinct IDs and send only explicit events to the relay', async () => {
    const h = await harness();
    h.api.setAnalyticsChoice('product', true);
    await emitBoth(h);
    await h.api.trackFrontendEvent('private.custom.event');
    assert.equal(h.captured.length, 1);
    const first = h.captured[0];
    assert.equal(first.url, 'https://z.clidey.com/i/v0/e/');
    assert.equal(first.options.method, 'POST');
    assert.equal(first.options.credentials, 'omit');
    assert.equal(first.options.referrerPolicy, 'no-referrer');
    assert.equal(first.options.redirect, 'error');
    assert.equal(first.event, 'ui.screen_viewed');
    assert.equal(first.distinct_id, JSON.parse(h.storage.get(product)).id);
    assert.equal(first.properties.source, 'web');
    assert.equal(first.properties.build_edition, 'ce');
    assert.equal(first.properties.client_type, 'browser');
    assert.equal(first.properties.section, 'sources');
    assert.equal(first.properties.$geoip_disable, true);
    assert.equal(first.properties.$process_person_profile, false);
    h.storage.set(diagnostics, h.storage.get(product));
    assert.equal(h.api.getStoredConsentState('diagnostics'), 'unknown');
    h.api.setAnalyticsChoice('diagnostics', true);
    h.api.setAnalyticsChoice('product', false);
    assert.ok(first.options.signal.aborted);
    await emitBoth(h);
    assert.equal(h.captured.length, 2);
    const second = h.captured[1];
    assert.equal(second.event, 'ui.client_failed');
    assert.equal(second.properties.error_type, 'TypeError');
    assert.notEqual(first.distinct_id, second.distinct_id);
    assert.doesNotMatch(JSON.stringify(h.captured), /private|app\.whodb\.com/);
    h.api.clearAnalyticsGrants();
    assert.ok(second.options.signal.aborted);
    assert.equal(h.storage.get(product), 'denied');
    assert.equal(h.storage.has(diagnostics), false);
    await emitBoth(h);
    assert.equal(h.captured.length, 2);
});

test('cross-tab changes cancel in-flight events and failed writes never grant permission', async () => {
    const h = await harness();
    h.api.setAnalyticsChoice('product', true);
    await emitBoth(h);
    h.storage.delete(product);
    h.listeners.storage({key: null});
    assert.ok(h.captured[0].options.signal.aborted);
    await emitBoth(h);
    h.api.setAnalyticsChoice('product', true);
    h.context.window.localStorage.setItem = () => { throw Error('blocked'); };
    h.api.setAnalyticsChoice('product', false);
    h.api.setAnalyticsChoice('diagnostics', true);
    await emitBoth(h);
    assert.equal(h.captured.length, 1);
});

test('browser privacy signals override a stored grant', async () => {
    for (const navigator of [{doNotTrack: '1'}, {globalPrivacyControl: true}]) {
        const h = await harness();
        h.api.setAnalyticsChoice('product', true);
        h.api.setAnalyticsChoice('diagnostics', true);
        h.context.navigator = navigator;
        await emitBoth(h);
        assert.equal(h.captured.length, 0);
    }
});

test('no network fallback and no retries on relay failure', async () => {
    const h = await harness();
    let attempts = 0;
    h.context.fetch = async () => { attempts++; throw Error('offline'); };
    h.api.setAnalyticsChoice('product', true);
    await emitBoth(h);
    assert.equal(attempts, 1);
});

test('disabled builds, UAT, local hosts and E2E never send, even with existing choices', async () => {
    const seed = await harness();
    seed.api.setAnalyticsChoice('product', true);
    seed.api.setAnalyticsChoice('diagnostics', true);
    for (const options of [{enabled: false}, {host: 'uat.example.test'}, {host: 'localhost'}, {e2e: true}]) {
        const h = await harness(options);
        if (options.host === 'uat.example.test') h.api.setRemoteAnalyticsHostAllowlist(['app.example.test']);
        for (const [key, value] of seed.storage) h.storage.set(key, value);
        h.api.initializeAnalytics();
        await emitBoth(h);
        assert.equal(h.captured.length, 0);
        assert.equal(h.context.window.__WHODB_ANALYTICS_DEBUG__?.length ?? 0, options.e2e ? 2 : 0);
    }
});

test('mobile crash reporting needs its own grant, strips everything else and aborts on withdrawal', async () => {
    const h = await harness();
    const grants = [];
    const reports = {take: async since => { grants.push(since); return {kind: 'crash', message: 'sensitive', frames: ['WhoDB+123', '/private/path', 'Other+89']}; }};
    h.api.setMobileAppPlatform('ios');
    h.api.installCrashReporting(reports, '1.2.3');
    h.api.setAnalyticsChoice('product', true);
    h.api.setAnalyticsChoice('diagnostics', true);
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(grants.filter(Boolean), []);
    assert.equal(h.captured.length, 0);
    h.api.setAnalyticsChoice('crashes', true);
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(h.captured.length, 1);
    const first = h.captured[0];
    assert.equal(first.event, 'mobile_app.crashed');
    assert.equal(first.url, 'https://z.clidey.com/i/v0/e/');
    assert.equal(first.options.credentials, 'omit');
    assert.equal(first.options.redirect, 'error');
    assert.equal(first.options.referrerPolicy, 'no-referrer');
    assert.deepEqual(first.properties, {
        platform: 'ios', app_version: '1.2.3', crash_type: 'crash', app_frames: ['WhoDB+123'],
        $geoip_disable: true, $process_person_profile: false,
    });
    assert.ok(first.distinct_id);
    assert.ok(![...h.storage.values()].join('').includes(first.distinct_id));
    h.api.setAnalyticsChoice('crashes', false);
    assert.equal(first.options.signal.aborted, true);
    assert.equal(grants.at(-1), 0);
    assert.equal(h.api.getStoredConsentState('product'), 'granted');
    h.api.setAnalyticsChoice('crashes', true);
    await new Promise(resolve => setImmediate(resolve));
    assert.notEqual(h.captured[1].distinct_id, first.distinct_id);
    h.api.clearAnalyticsGrants();
    assert.equal(grants.at(-1), 0);
});

test('no crash delivery after withdrawal, in paused builds or with unexpected native data', async () => {
    for (const options of [{ enabled: false }, { host: 'localhost' }, { e2e: true }, {}]) {
        const h = await harness(options);
        h.api.setMobileAppPlatform('android');
        let finish;
        const reports = {take: since => since ? new Promise(resolve => { finish = resolve; }) : Promise.resolve(null)};
        h.api.installCrashReporting(reports, '1.2.3');
        h.api.setAnalyticsChoice('crashes', true);
        if (Object.keys(options).length) assert.equal(finish, undefined);
        else {
            h.api.setAnalyticsChoice('crashes', false);
            finish({kind: 'crash'});
            h.api.setAnalyticsChoice('crashes', true);
            finish('private SQL and account details');
        }
        await new Promise(resolve => setImmediate(resolve));
        assert.equal(h.captured.length, 0);
    }
});

test('paused builds, privacy signals and old receipts cannot restore a native grant', async () => {
    for (const reason of ['paused', 'privacy', 'old', 'wrong-purpose']) {
        const h = await harness({enabled: reason !== 'paused'});
        if (reason === 'privacy') h.context.navigator = {globalPrivacyControl: true};
        const key = 'whodb.analytics.crashes';
        const prior = {version: 2, purpose: reason === 'wrong-purpose' ? 'product' : 'crashes', grantedAt: Date.now()};
        h.storage.set(key, reason === 'old' ? 'granted' : JSON.stringify(prior));
        const calls = [];
        h.api.setMobileAppPlatform('android');
        h.api.installCrashReporting({take: async since => { calls.push(since); return {kind: 'crash'}; }}, '1.2.3');
        h.context.navigator = {};
        h.listeners.online();
        await new Promise(resolve => setImmediate(resolve));
        assert.deepEqual(calls, [0]);
        assert.equal(h.captured.length, 0);
    }
});
