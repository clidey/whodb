/*
 * Copyright 2025 Clidey, Inc.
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

import {useSyncExternalStore} from 'react';
import {Label, Switch} from '@clidey/ux';
import {analyticsChoiceAvailable, getStoredConsentState, hasCrashReporting, onConsentChange, setAnalyticsChoice} from '@/config/posthog';
import {useTranslation} from '@/hooks/use-translation';
import {ExternalLink} from '@/utils/external-links';

/** Independent, revocable choices for this browser or web view. */
export function AnalyticsPreferences({showPrivacyLink = true}: {showPrivacyLink?: boolean}) {
    const {t} = useTranslation('components/analytics-preferences');
    const product = useSyncExternalStore(onConsentChange, () => getStoredConsentState('product'));
    const diagnostics = useSyncExternalStore(onConsentChange, () => getStoredConsentState('diagnostics'));
    const crashes = useSyncExternalStore(onConsentChange, () => getStoredConsentState('crashes'));
    const available = analyticsChoiceAvailable();
    return (
        <>
            <div className="flex justify-between gap-4">
                <div>
                    <Label htmlFor="settings-metrics">{t('product')}</Label>
                    <p className="text-sm text-muted-foreground">{available ? t('productDetails') : t('paused')}</p>
                </div>
                <Switch id="settings-metrics" disabled={!available} checked={product === 'granted'}
                        onCheckedChange={enabled => { setAnalyticsChoice('product', enabled); }}/>
            </div>
            {available && (
                <div className="flex justify-between gap-4">
                    <div>
                        <Label htmlFor="settings-diagnostics">{t('diagnostics')}</Label>
                        <p className="text-sm text-muted-foreground">{t('diagnosticsDetails')}</p>
                    </div>
                    <Switch id="settings-diagnostics" checked={diagnostics === 'granted'}
                            onCheckedChange={enabled => { setAnalyticsChoice('diagnostics', enabled); }}/>
                </div>
            )}
            {hasCrashReporting() && (
                <div className="flex justify-between gap-4">
                    <div>
                        <Label htmlFor="settings-crashes">{t('crashes')}</Label>
                        <p className="text-sm text-muted-foreground">{available ? t('crashDetails') : t('crashPaused')}</p>
                    </div>
                    <Switch id="settings-crashes" disabled={!available} checked={crashes === 'granted'}
                            onCheckedChange={enabled => { setAnalyticsChoice('crashes', enabled); }}/>
                </div>
            )}
            {showPrivacyLink && <ExternalLink href="https://whodb.com/privacy">{t('privacy')}</ExternalLink>}
        </>
    );
}
