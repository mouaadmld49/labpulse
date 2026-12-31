@echo off
rem Script de demarrage de l'ordinateur, pour une strategie de groupe.
rem Remplace ADRESSE et CLE, puis lis docs/INSTALL.md.
rem Le resultat est dans C:\ProgramData\LabPulse\install.log
"%~dp0labpulse-agent.exe" install -quiet -server https://ADRESSE -key CLE
