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

import { test, expect, forEachDatabase, skipIfNoFeature } from '../../support/test-fixture.mjs';
import { hasFeature } from '../../support/database-config.mjs';
import { TIMEOUT } from '../../support/helpers/test-utils.mjs';

async function verifyOverwriteUnavailable(whodb, page, table) {
    await whodb.data(table);
    const original = await whodb.getTableData();
    const previewRequest = page.waitForRequest(r => r.url().endsWith('/api/query')
        && r.postDataJSON()?.operationName === 'AnalyzeMockDataDependencies');
    await whodb.selectMockData();
    const request = await previewRequest;
    await expect(page.getByTestId('mock-data-sheet')).toContainText('does not support atomic mock-data overwrite');
    await page.getByTestId('mock-data-handling-select').click();
    await expect(page.locator('[data-value="overwrite"]')).toBeDisabled();

    const response = await page.request.post('/api/query', {
        headers: { 'X-Csrf-Token': request.headers()['x-csrf-token'] },
        data: {
            query: 'mutation VerifyOverwrite($input: MockDataGenerationInput!) { GenerateMockData(input: $input) { AmountGenerated } }',
            variables: { input: { Ref: request.postDataJSON().variables.ref, RowCount: 2, Method: 'Normal', OverwriteExisting: true } },
        },
    });
    expect((await response.json()).errors?.[0]?.message).toContain('does not support atomic mock-data overwrite');
    await whodb.data(table);
    expect(await whodb.getTableData()).toEqual(original);
}

test.describe('Mock Data Generation', () => {

    // Mock data generation can be slow under parallel load (especially ClickHouse)
    test.setTimeout(120_000);

    // SQL Databases with mock data support
    forEachDatabase('sql', (db) => {
        const supportedTable = db.mockData.supportedTable;
        const overwriteTable = db.mockData.overwriteTable ?? supportedTable;
        const supportsOverwrite = db.mockData.atomicOverwrite !== false;
        const tableWithFKs = db.mockData.tableWithFKs;

        test('shows mock data generation UI', async ({ whodb, page }) => {
            await whodb.data(supportedTable);

            await whodb.selectMockData();

            // Verify dialog and note appeared
            await expect(page.locator('[data-testid="mock-data-sheet"]')).toBeVisible();
            await expect(page.locator('text=Note')).toBeVisible();
            await expect(page.locator('[data-testid="mock-data-generate-button"]')).toBeVisible();

            // Close dialog
            await page.keyboard.press('Escape');
        });

        test('enforces maximum row count limit', async ({ whodb, page }) => {
            await whodb.data(supportedTable);

            await whodb.selectMockData();

            // Try to exceed max count (should clamp to 200)
            const rowsInput = page.locator('[data-testid="mock-data-rows-input"]');
            await rowsInput.fill('300');
            const val = await rowsInput.inputValue();
            expect(parseInt(val, 10)).toEqual(200);

            await page.keyboard.press('Escape');
        });

        test(supportsOverwrite ? 'shows overwrite confirmation dialog' : 'disables overwrite and explains why', async ({ whodb, page }) => {
            if (!supportsOverwrite) {
                await verifyOverwriteUnavailable(whodb, page, overwriteTable);
                return;
            }
            await whodb.data(overwriteTable);

            await whodb.selectMockData();

            // Set row count
            await whodb.setMockDataRows(10);

            // Switch to Overwrite mode
            await whodb.setMockDataHandling('overwrite');

            // Click Generate
            await whodb.generateMockData();

            // Should show confirmation
            await expect(page.locator('[data-testid="mock-data-overwrite-button"]')).toBeVisible();

            // Cancel instead of confirming
            await page.keyboard.press('Escape');
        });

        test('generates mock data and adds rows to table', async ({ whodb, page }) => {
            let initialCount;

            await test.step('get initial count', async () => {
                await whodb.data(supportedTable);

                // Get initial total count from UI
                const totalText = await page.locator('[data-testid="total-count-top"]').textContent();
                initialCount = parseInt(totalText.replace(/[^0-9]/g, ''), 10) || 0;
            });

            await test.step('generate mock data', async () => {
                await whodb.selectMockData();

                // Generate 5 rows (append mode - default)
                await whodb.setMockDataRows(5);
                await whodb.generateMockData();

                // Wait for success toast (ClickHouse can take 40s+ for mock data generation)
                await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });

                // Sheet should close after success
                await expect(page.locator('[data-testid="mock-data-sheet"]')).not.toBeAttached();
            });

            await test.step('verify count increased', async () => {
                // Verify Total Count increased by exactly 5
                await expect(page.locator('[data-testid="total-count-top"]')).toHaveText(
                    new RegExp(String(initialCount + 5)),
                    { timeout: TIMEOUT.SLOW }
                );
            });
        });

        // Skip FK dependency test for databases without FK support (e.g., ClickHouse)
        if (tableWithFKs) {
            test('shows dependency preview for tables with foreign keys', async ({ whodb, page }) => {
                await whodb.data(tableWithFKs, { waitForRows: false });

                await whodb.selectMockData();

                // Set row count to trigger dependency analysis
                await whodb.setMockDataRows(10);

                // Should show dependency preview with parent tables
                await expect(page.locator('text=Tables to populate')).toBeVisible();
                await expect(page.locator('text=Total:')).toBeVisible();

                // Generate button should be enabled (FK tables now supported)
                await expect(page.locator('[data-testid="mock-data-generate-button"]')).not.toBeDisabled();

                await page.keyboard.press('Escape');
            });

            test('generates mock data for FK table and populates parent tables', async ({ whodb, page }) => {
                let initialCount;

                await test.step('get initial count', async () => {
                    await whodb.data(tableWithFKs, { waitForRows: false });

                    // Get initial total count
                    const totalText = await page.locator('[data-testid="total-count-top"]').textContent();
                    initialCount = parseInt(totalText.replace(/[^0-9]/g, ''), 10) || 0;
                });

                await test.step('generate mock data', async () => {
                    await whodb.selectMockData();

                    // Generate rows for FK table
                    await whodb.setMockDataRows(5);
                    await whodb.generateMockData();

                    // Wait for success toast - FK generation may take longer
                    await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });

                    // Sheet should close after success
                    await expect(page.locator('[data-testid="mock-data-sheet"]')).not.toBeAttached();
                });

                await test.step('verify count increased', async () => {
                    // Verify Total Count increased by at least 5
                    await expect(async () => {
                        const newText = await page.locator('[data-testid="total-count-top"]').textContent();
                        const newCount = parseInt(newText.replace(/[^0-9]/g, ''), 10);
                        expect(newCount).toBeGreaterThanOrEqual(initialCount + 5);
                    }).toPass({ timeout: TIMEOUT.SLOW });
                });
            });

            // Edge case: Low row count with FK tables (bug fix verification)
            // Previously failed with FK constraint error when generating < 5 rows
            test('generates low row count (1-3 rows) for FK table successfully', async ({ whodb, page }) => {
                let initialCount;

                await test.step('get initial count', async () => {
                    await whodb.data(tableWithFKs, { waitForRows: false });

                    // Get initial total count
                    const totalText = await page.locator('[data-testid="total-count-top"]').textContent();
                    initialCount = parseInt(totalText.replace(/[^0-9]/g, ''), 10) || 0;
                });

                await test.step('generate mock data', async () => {
                    await whodb.selectMockData();

                    // Generate only 2 rows - previously this would fail with FK constraint error
                    await whodb.setMockDataRows(2);
                    await whodb.generateMockData();

                    // Should succeed without FK constraint errors
                    await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });

                    // Sheet should close
                    await expect(page.locator('[data-testid="mock-data-sheet"]')).not.toBeAttached();
                });

                await test.step('verify count increased', async () => {
                    // Verify Total Count increased by at least 2
                    await expect(async () => {
                        const newText = await page.locator('[data-testid="total-count-top"]').textContent();
                        const newCount = parseInt(newText.replace(/[^0-9]/g, ''), 10);
                        expect(newCount).toBeGreaterThanOrEqual(initialCount + 2);
                    }).toPass({ timeout: TIMEOUT.SLOW });
                });
            });

            // Comprehensive FK verification: checks row counts and FK->PK relationships
            // Note: Uses append mode because overwrite can fail when target table has child FK references
            // (e.g., orders is referenced by order_items and payments)
            test('verifies correct row counts and FK references after generation', async ({ whodb, page }) => {
                const fkRelationship = db.mockData.fkRelationships?.[tableWithFKs];
                if (!fkRelationship) {
                    test.skip();
                    return;
                }

                const { parentTable, fkColumn, parentPkColumn } = fkRelationship;
                const rowsToGenerate = 5;
                let initialParentCount;
                let initialFkTableCount;
                let expectedParentRows = 0;
                const parentPKs = new Set();

                await test.step('get initial counts', async () => {
                    // Step 1: Get initial parent table Total Count
                    await whodb.data(parentTable, { waitForRows: false });
                    const parentTotalText = await page.locator('[data-testid="total-count-top"]').textContent();
                    initialParentCount = parseInt(parentTotalText.replace(/[^0-9]/g, ''), 10) || 0;

                    // Step 2: Get initial FK table Total Count
                    await whodb.data(tableWithFKs, { waitForRows: false });
                    const fkTotalText = await page.locator('[data-testid="total-count-top"]').textContent();
                    initialFkTableCount = parseInt(fkTotalText.replace(/[^0-9]/g, ''), 10) || 0;
                });

                await test.step('generate mock data', async () => {
                    // Step 3: Open mock data dialog and set row count
                    await whodb.selectMockData();
                    await whodb.setMockDataRows(rowsToGenerate);

                    // Step 4: Parse the dependency preview to get expected parent row count
                    await expect(page.locator('text=Tables to populate')).toBeVisible();
                    const sheetEl = page.locator('[data-testid="mock-data-sheet"]');
                    const parentRow = sheetEl.locator(`text=${parentTable}`).locator('..');
                    const rowText = await parentRow.textContent();
                    const match = rowText.match(/(\d+)\s*rows?/);
                    if (match) {
                        expectedParentRows = parseInt(match[1], 10);
                    }

                    // Step 5: Generate mock data (append mode - default)
                    await whodb.generateMockData();
                    await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });
                });

                await test.step('verify parent table', async () => {
                    // Step 6: Verify parent table Total Count increased
                    await whodb.data(parentTable);
                    await expect(async () => {
                        const newText = await page.locator('[data-testid="total-count-top"]').textContent();
                        const newCount = parseInt(newText.replace(/[^0-9]/g, ''), 10);
                        expect(newCount).toBeGreaterThanOrEqual(initialParentCount + expectedParentRows);
                    }).toPass({ timeout: TIMEOUT.SLOW });

                    // Step 7: Collect parent PKs
                    const parentData = await whodb.getTableData();
                    const pkColIndex = parentData.columns.findIndex((text) => (
                        text.trim().toLowerCase() === parentPkColumn.toLowerCase()
                    ));

                    if (pkColIndex !== -1) {
                        for (const row of parentData.rows) {
                            const pkValue = row[pkColIndex];
                            if (pkValue && pkValue.trim()) {
                                parentPKs.add(pkValue.trim());
                            }
                        }
                    }
                });

                await test.step('verify FK references', async () => {
                    // Step 8: Navigate to FK table and verify Total Count increased
                    await whodb.data(tableWithFKs);
                    await expect(async () => {
                        const newText = await page.locator('[data-testid="total-count-top"]').textContent();
                        const newCount = parseInt(newText.replace(/[^0-9]/g, ''), 10);
                        expect(newCount).toBeGreaterThanOrEqual(initialFkTableCount + rowsToGenerate);
                    }).toPass({ timeout: TIMEOUT.SLOW });

                    // Step 9: Verify FK values exist in parent PKs
                    if (parentPKs.size > 0) {
                        const fkData = await whodb.getTableData();
                        const fkColIndex = fkData.columns.findIndex((text) => (
                            text.trim().toLowerCase() === fkColumn.toLowerCase()
                        ));

                        if (fkColIndex !== -1) {
                            for (const row of fkData.rows) {
                                const fkValue = row[fkColIndex];
                                if (fkValue && fkValue.trim() !== 'NULL' && fkValue.trim() !== '') {
                                    expect(parentPKs.has(fkValue.trim()),
                                        `FK value ${fkValue.trim()} should exist in parent PKs`).toBe(true);
                                }
                            }
                        }
                    }
                });
            });
        }

        if (['Postgres', 'DuckDB', 'Sqlite3'].includes(db.type)) {
            test('preserves the original rows when replacement fails', async ({ whodb, page }) => {
                const request = page.waitForRequest(r => r.url().endsWith('/api/query') && r.headers()['x-csrf-token']);
                await whodb.data(supportedTable);
                const csrf = (await request).headers()['x-csrf-token'];
                const sql = async query => {
                    const response = await page.request.post('/api/query', {
                        headers: { 'X-Csrf-Token': csrf },
                        data: {
                            query: 'query VerifyOverwrite($query: String!) { RunSourceQuery(query: $query) { Rows } }',
                            variables: { query },
                        },
                    });
                    const body = await response.json();
                    expect(body.errors).toBeUndefined();
                    return body.data.RunSourceQuery.Rows;
                };
                const name = `overwrite_test_${Date.now()}`;
                const parent = db.sql.schemaPrefix + name;
                const child = parent + '_child';
                const hasChild = db.type === 'Postgres';

                await sql(`CREATE TABLE ${parent} (id INTEGER PRIMARY KEY CHECK (id = 1), label VARCHAR(40) NOT NULL)`);
                try {
                    await sql(`INSERT INTO ${parent} VALUES (1, 'original')`);
                    if (hasChild) {
                        await sql(`CREATE TABLE ${child} (id INTEGER REFERENCES ${parent}(id), label VARCHAR(40))`);
                        await sql(`INSERT INTO ${child} VALUES (1, 'original child')`);
                    }
                    await whodb.data(name);
                    await whodb.selectMockData();
                    await whodb.setMockDataRows(2);
                    await whodb.setMockDataHandling('overwrite');
                    await whodb.generateMockData();
                    const sheet = page.getByTestId('mock-data-sheet');
                    await expect(sheet).toContainText(name);
                    if (hasChild) await expect(sheet).toContainText(name + '_child');
                    const mutation = page.waitForResponse(r => r.url().endsWith('/api/query')
                        && r.request().postDataJSON()?.operationName === 'GenerateMockData');
                    await whodb.confirmMockDataOverwrite();
                    const result = await (await mutation).json();
                    expect(result.errors?.[0]?.message).toMatch(/constraint|replacement rows/i);
                    expect(await sql(`SELECT id, label FROM ${parent}`)).toEqual([['1', 'original']]);
                    if (hasChild) expect(await sql(`SELECT id, label FROM ${child}`)).toEqual([['1', 'original child']]);
                } finally {
                    if (hasChild) await sql(`DROP TABLE IF EXISTS ${child}`);
                    await sql(`DROP TABLE ${parent}`);
                }
            });
        }

        // Run destructive cases after all tests that use the seeded relationships.
        const expectFKRollback = db.mockData.overwriteRejectsReferencedParent === true;
        const testName = expectFKRollback
            ? 'rolls back child deletes when the referenced parent cannot be replaced'
            : 'executes overwrite mode and replaces existing rows';

        test(testName, async ({ whodb, page }) => {
            test.skip(!supportsOverwrite, 'This source supports append only');
            let childrenBefore, parentBefore;
            if (expectFKRollback) {
                await whodb.data('order_items');
                childrenBefore = await whodb.getTableData();
                await whodb.data(overwriteTable);
                parentBefore = await whodb.getTableData();
            }
            await test.step('setup mock data dialog', async () => {
                await whodb.data(overwriteTable);

                await whodb.selectMockData();

                // Set row count
                await whodb.setMockDataRows(5);

                // Switch to Overwrite mode
                await whodb.setMockDataHandling('overwrite');
            });

            await test.step('generate with overwrite', async () => {
                // Click Generate - shows confirmation
                await whodb.generateMockData();

                // Confirm overwrite
                await expect(page.locator('[data-testid="mock-data-overwrite-button"]')).toBeVisible();
                await page.locator('[data-testid="mock-data-overwrite-button"]').click();

                if (expectFKRollback) {
                    await expect(page.getByText(/foreign key constraint/i)).toBeVisible();
                    await page.keyboard.press('Escape');
                    return;
                }

                // Wait for success toast - FK-safe clearing may take longer
                await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });

                // Sheet should close after success
                await expect(page.locator('[data-testid="mock-data-sheet"]')).not.toBeAttached();
            });

            await test.step('verify count', async () => {
                if (expectFKRollback) {
                    await whodb.data(overwriteTable);
                    expect(await whodb.getTableData()).toEqual(parentBefore);
                    await whodb.data('order_items');
                    expect(await whodb.getTableData()).toEqual(childrenBefore);
                    return;
                }
                // Verify Total Count is exactly 5 (overwrite replaces all)
                await expect(async () => {
                    const text = await page.locator('[data-testid="total-count-top"]').textContent();
                    const count = parseInt(text.replace(/[^0-9]/g, ''), 10);
                    expect(count).toEqual(5);
                }).toPass({ timeout: TIMEOUT.SLOW });
            });
        });

        // Test mock data generation for data_types table (covers all column types)
        // This validates type-specific generation: smallint limits, decimal precision, etc.
        test('generates mock data for data_types table with various column types', async ({ whodb, page }) => {
            const dataTypesTable = Object.hasOwn(db.mockData ?? {}, 'dataTypesTable')
                ? db.mockData.dataTypesTable
                : db.dataTypesTable;
            const rowCount = db.mockData?.dataTypesRowCount ?? 100;
            if (!dataTypesTable) {
                test.skip();
                return;
            }

            let initialCount = 0;
            await test.step('setup', async () => {
                await whodb.data(dataTypesTable);
                if (!supportsOverwrite) {
                    const total = await page.getByTestId('total-count-top').innerText();
                    initialCount = Number(total.replace(/[^0-9]/g, ''));
                }

                await whodb.selectMockData();

                await whodb.setMockDataRows(rowCount);
                if (supportsOverwrite) await whodb.setMockDataHandling('overwrite');
            });

            await test.step('generate rows', async () => {
                await whodb.generateMockData();

                if (supportsOverwrite) await whodb.confirmMockDataOverwrite();

                // Wait for success - type generation may require more time
                await expect(page.locator('text=Successfully Generated')).toBeVisible({ timeout: 60000 });

                // Sheet should close
                await expect(page.locator('[data-testid="mock-data-sheet"]')).not.toBeAttached();
            });

            await test.step('verify count', async () => {
                // Verify Total Count is exactly the requested row count.
                await expect(async () => {
                    const text = await page.locator('[data-testid="total-count-top"]').textContent();
                    const count = parseInt(text.replace(/[^0-9]/g, ''), 10);
                    expect(count).toEqual(initialCount + rowCount);
                }).toPass({ timeout: TIMEOUT.SLOW });
            });
        });
    }, { features: ['mockData'] });

    forEachDatabase('document', (db) => {
        test('rejects overwrite before modifying the collection', async ({ whodb, page }) => {
            await verifyOverwriteUnavailable(whodb, page, db.mockData.supportedTable);
        });
    }, { databases: ['mongodb', 'ferretdb'], features: ['mockData'] });

    // Document Databases - mock data not supported (inverse: runs when feature is NOT present)
    // Note: ElasticSearch is excluded from mock data tests entirely due to connection instability
    forEachDatabase('document', (db) => {
        if (hasFeature(db, 'mockData')) {
            return; // Only run if mock data is NOT supported
        }
        if (skipIfNoFeature(db, 'mockData')) {
            return;
        }

        test('shows not allowed message for document databases', async ({ whodb, page }) => {
            await whodb.data('orders');

            await whodb.selectMockData();

            await whodb.generateMockData();

            await expect(page.locator('text=Mock Data Generation Is Not Allowed for This Table')).toBeAttached();
        });
    });

});
