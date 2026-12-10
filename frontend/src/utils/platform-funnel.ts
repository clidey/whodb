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

import type { LocalLoginProfile, SourceCredentialValue } from "@/store/auth";
import { valuesToMap } from "./source-credentials";

/** The WhoDB Platform (hosted) base URL. */
export const PLATFORM_URL = "https://app.whodb.com";

/** Endpoint that stages CE connections and returns a short-lived import token. */
export const PLATFORM_IMPORT_ENDPOINT = `${PLATFORM_URL}/api/ce-import`;

/** The CE surface a platform funnel interaction originated from. */
export type PlatformFunnelTrigger =
    | "sidebar"
    | "source_picker"
    | "backup_nudge";

/**
 * Builds an attributed WhoDB Platform URL. Every outbound platform link carries
 * UTM parameters so hosted-side conversion can be traced back to the CE entry
 * point that produced it.
 */
export const buildPlatformUrl = (trigger: PlatformFunnelTrigger, path = "/", extraParams?: Record<string, string>): string => {
    const url = new URL(path, PLATFORM_URL);
    for (const [key, value] of Object.entries(extraParams ?? {})) {
        url.searchParams.set(key, value);
    }
    url.searchParams.set("utm_source", "ce");
    url.searchParams.set("utm_medium", "app");
    url.searchParams.set("utm_campaign", trigger);
    return url.toString();
};

/** A key/value advanced field carried alongside a connection. */
export type PlatformImportAdvanced = {
    Key: string;
    Value: string;
};

/**
 * A single connection handed to WhoDB Platform for import. Mirrors the platform
 * `CreateSourceInput`. `password` is included only when the user explicitly
 * consents; otherwise it is omitted and re-entered on the hosted side.
 */
export type PlatformImportConnection = {
    name: string;
    databaseType: string;
    hostname: string;
    port: string;
    username: string;
    password?: string;
    database: string;
    advanced: PlatformImportAdvanced[];
};

/** The staging response returned by the platform import endpoint. */
export type PlatformImportStageResult = {
    token: string;
    expiresAt: string;
};

// Inactive local profiles do not pass through the server's export resolver.
// Keep only known connection options when the user leaves credentials unchecked.
const publicAdvancedOptions = new Set([
    "Search Path", "SSL Mode", "SSL Server Name", "Parse Time", "Loc",
    "DNS Enabled", "HTTP Protocol", "Readonly", "Debug",
]);

/**
 * Maps a saved CE connection profile to the platform import shape. Port is
 * pulled out of the profile's advanced values (where connectors store it) and
 * the remaining advanced entries are carried through. Secret values travel only
 * with consent; otherwise their keys remain with empty values for re-entry.
 * For the active connection, sessionValues carries the server-authorized export.
 */
export const buildImportConnection = (profile: LocalLoginProfile, includeCredentials: boolean, sessionValues?: SourceCredentialValue[]): PlatformImportConnection => {
    const values = sessionValues ? valuesToMap(sessionValues) : null;
    const advanced = sessionValues
        ? sessionValues.filter(({ Key }) => !["Hostname", "Database", "Username", "Password"].includes(Key))
        : profile.Advanced;
    const port = advanced.find(value => value.Key === "Port")?.Value ?? "";
    const details = {
        name: profile.DisplayName ?? profile.Id,
        databaseType: profile.Type,
        hostname: values ? values.Hostname ?? "" : profile.Hostname,
        port,
        database: values ? values.Database ?? "" : profile.Database,
    };
    if (profile.Saved || profile.IsEnvironmentDefined || profile.Source) {
        return { ...details, username: "", advanced: [] };
    }

    const password = values ? values.Password : profile.Password;
    return {
        ...details,
        username: values ? values.Username ?? "" : profile.Username,
        ...(includeCredentials && password ? { password } : {}),
        advanced: advanced.filter(value => value.Key !== "Port").map(({ Key, Value }) => ({
            Key,
            Value: includeCredentials || publicAdvancedOptions.has(Key) ? Value : "",
        })),
    };
};

/**
 * Stages the selected connections on WhoDB Platform and returns a short-lived
 * token. Sent as a `text/plain` POST so the browser issues a simple request
 * with no CORS preflight; the platform endpoint is public and origin-permissive.
 */
export const postConnectionsToPlatform = async (connections: PlatformImportConnection[]): Promise<PlatformImportStageResult> => {
    const response = await fetch(PLATFORM_IMPORT_ENDPOINT, {
        method: "POST",
        headers: { "Content-Type": "text/plain" },
        body: JSON.stringify({ connections }),
    });
    if (!response.ok) {
        throw new Error(`Platform import staging failed with status ${response.status}`);
    }
    return response.json() as Promise<PlatformImportStageResult>;
};

/** Builds the landing URL a CE user opens after staging connections. */
export const buildPlatformImportLandingUrl = (token: string, trigger: PlatformFunnelTrigger): string => {
    return buildPlatformUrl(trigger, "/import", { token });
};
