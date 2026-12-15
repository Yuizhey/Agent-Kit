# Let Docker Compose control service startup order

The developer usually starts the entire project with one Docker Compose command.
To avoid duplicating dependency rules, the panel lets Compose start services and wait for readiness as configured in the project.
The developer can define dependencies in the panel for components that use separate launch commands.
