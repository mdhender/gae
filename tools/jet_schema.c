/* Read Jet 3 table definitions, including cached ODBC tables skipped by mdb-schema.
 * Never fetch application rows or follow a connection string. */
#include <mdbtools.h>
#include <stdio.h>

static void property(MdbColumn *column, const char *key) {
    const char *value = mdb_col_get_prop(column, key);
    char *escaped = g_strescape(value ? value : "", NULL);
    printf("\t%s", escaped);
    g_free(escaped);
}

int main(int argc, char **argv) {
    if (argc != 2) return 1;
    MdbHandle *mdb = mdb_open(argv[1], MDB_NOFLAGS);
    if (!mdb || !mdb_read_catalog(mdb, MDB_ANY)) return 1;
    /* libmdb masks the catalog type, so reports also appear as type 4.
     * Accept only the exact page and name pairs selected from MSysObjects. */
    unsigned long page;
    char name[1024];
    while (scanf("%lu\t%1023[^\n]", &page, name) == 2) {
        MdbCatalogEntry *entry = NULL;
        for (unsigned i = 0; i < mdb->num_catalog; i++) {
            MdbCatalogEntry *item = g_ptr_array_index(mdb->catalog, i);
            if (item->table_pg == page && !g_strcmp0(name, item->object_name)) {
                entry = item;
                break;
            }
        }
        if (!entry) return 1;
        MdbTableDef *table = mdb_read_table(entry);
        if (!table || !mdb_read_columns(table)) {
            fprintf(stderr, "Cannot read table %s\n", entry->object_name);
            return 1;
        }
        for (unsigned j = 0; j < table->num_cols; j++) {
            MdbColumn *col = g_ptr_array_index(table->columns, j);
            printf("C\t%s\t%u\t%s\t%d\t%d\t%d", table->name, j + 1, col->name,
                   col->col_type, col->col_size, col->is_long_auto || col->is_uuid_auto);
            property(col, "Required");
            property(col, "AllowZeroLength");
            property(col, "DefaultValue");
            property(col, "ValidationRule");
            putchar('\n');
        }
        if (table->num_idxs) mdb_read_indices(table);
        if (table->num_idxs && (!table->indices || table->indices->len != table->num_idxs)) return 1;
        for (unsigned j = 0; j < table->num_idxs; j++) {
            MdbIndex *idx = g_ptr_array_index(table->indices, j);
            if (idx->index_type == 2) continue; /* MSysRelationships */
            printf("I\t%s\t%s\t%u\t%u", table->name, idx->name, idx->index_type, idx->flags);
            for (unsigned k = 0; k < idx->num_keys; k++) {
                unsigned pos = idx->key_col_num[k] - 1;
                if (pos >= table->num_cols) return 1;
                MdbColumn *col = g_ptr_array_index(table->columns, pos);
                printf("\t%s:%s", col->name, idx->key_col_order[k] == MDB_ASC ? "asc" : "desc");
            }
            putchar('\n');
        }
        mdb_free_tabledef(table);
    }
    mdb_close(mdb);
    return 0;
}
