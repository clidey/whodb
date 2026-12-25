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

import { test, expect } from '@playwright/test';

const profile = {
    Alias: 'reports', Id: 'test-profile', Type: 'Postgres', Values: [{ Key: 'Database', Value: 'reports' }],
    IsEnvironmentDefined: true, Source: 'environment', SSLConfigured: false,
};

for (const { name, profiles, operation } of [
    { name: 'preconfigured profile', profiles: [profile], operation: 'LoginWithSourceProfile' },
    { name: 'manual login', profiles: [], operation: 'LoginSource' },
]) {
    test(`database switch after a reload keeps the login type (${name})`, async ({ page }) => {
        await page.addInitScript(() => localStorage.setItem('whodb.analytics.consent', 'denied'));
        const logins = [];
        await page.route('**/api/query', route => {
            const request = route.request().postDataJSON();
            if (request.operationName === 'SourceTypes') return route.continue();
            if (request.operationName.startsWith('Login')) logins.push(request);
            return route.fulfill({ json: { data: {
                SourceProfiles: profiles,
                SourceSession: { id: profile.Id, sourceType: profile.Type, database: 'reports' },
                SourceSessionMetadata: { sourceType: profile.Type, queryLanguages: [], typeDefinitions: [], operators: [], aliasMap: [] },
                SourceFieldOptions: ['reports', 'archive'],
                Schema: [], SourceObjects: [],
                SettingsConfig: { DisableCredentialForm: profiles.length > 0, MaxPageSize: 10000 },
                Health: { Server: 'healthy', Database: 'healthy' },
                LoginSource: { Status: true }, LoginWithSourceProfile: { Status: true },
            } } });
        });
        await page.goto('/storage-unit');
        await page.reload();
        await page.getByTestId('sidebar-database').click();
        await page.getByRole('option', { name: 'archive' }).click();
        await expect.poll(() => logins.map(login => login.operationName)).toEqual([operation]);
        const { Id, Values } = logins[0].variables.profile ?? logins[0].variables.credentials;
        expect(Id).toBe(profile.Id);
        expect(Values).toEqual([{ Key: 'Database', Value: 'archive' }]);
    });
}
