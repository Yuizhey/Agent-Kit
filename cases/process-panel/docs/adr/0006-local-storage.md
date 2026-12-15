# Store local data in SQLite

Each installation keeps its own settings, projects, process history, and resource metrics.
Use SQLite so the developer can run the panel without installing or administering a database server.
The local Go service owns the database file and handles all queries.

## When to reconsider

Additional browser clients can use the same service without opening the database file themselves.
Consider PostgreSQL if multiple service instances need to share a database or measured write contention delays monitoring and commands.
