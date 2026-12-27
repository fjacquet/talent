# Importer un relevé

**Importer** se trouve dans **Opérations**, dans **Comptes** et sur l'accueil tant qu'il n'y a aucun
compte. Rien n'est écrit avant que vous n'ayez vu l'aperçu.

## Les fichiers

Talent lit les relevés camt.053, les exports CSV de Revolut et de Viseca, et les autres fichiers CSV.
Un fichier fait 10 Mo et 5 000 lignes au plus : un long historique s'exporte par périodes. Plusieurs
fichiers choisis ensemble passent l'un après l'autre, dans l'ordre de leurs noms. Si vous rechargez la
page, l'aperçu en cours est gardé sur le serveur ; les fichiers suivants sont à choisir à nouveau. Vous
n'avez qu'un aperçu à la fois : un nouveau fichier remplace le précédent. Le fichier lui-même n'est pas
gardé, seulement les lignes lues.

## Un CSV inconnu

La première fois, indiquez la colonne de chaque champ, l'écriture de la date, le signe des décimales
et, s'il n'y a pas de colonne pour elle, la devise. Les premières lignes montrent ce que Talent lira.
Le choix est retenu au premier import écrit, pour les fichiers qui ont les mêmes titres de colonnes.
Une ligne placée au-dessus des titres et qui se lit comme un mouvement est mise de côté : elle est
montrée avec les lignes illisibles, et le reste du fichier est lu.
Si le fichier ne nomme pas de devise et que vous avez des comptes en plusieurs devises, Talent la fait
confirmer à chaque fois. **Corriger les colonnes**, dans l'aperçu, les redemande ; après un rechargement
de la page, choisissez à nouveau le fichier.

## Un compte inconnu

Le compte est créé avec ce que dit le fichier, et vous pouvez tout corriger avant : nom, type, solde et
date de départ. Vous pouvez aussi choisir un compte existant de la même devise. Quand le fichier donne
l'IBAN, Talent propose le nom et le site de la banque ; si le champ du site reste rempli, il y cherche le
logo.

## Vérifier

Seuls les doutes demandent une réponse : deux saisies possibles pour la même ligne, un virement entre
vos comptes, une opération peut-être déjà venue d'un autre fichier. Le reste est listé par jour. Sur
une ligne nouvelle, vous pouvez changer la catégorie, refuser une liaison ou un virement proposé, ou ne
pas l'importer. Une ligne illisible est montrée avec sa raison et son texte.

Dans un CSV, une ligne du premier ou du dernier jour peut passer à tort pour déjà importée, quand un
autre fichier a coupé cette journée en deux. Talent l'annonce au-dessus de la liste, et **L'ajouter
quand même** la reprend.

Si les comptes changent pendant que vous vérifiez, Talent n'écrit rien : il montre l'aperçu à jour et
garde vos réponses.

## Après l'import

Talent compare son solde avec celui de la banque, quand le fichier le donne. Un écart peut venir d'une
saisie absente du relevé, d'une ligne non importée, d'un solde de départ à corriger ou d'une période
dont le relevé manque. De là, vous rejoignez les opérations sans catégorie et les virements qui
attendent leur autre côté.

Le détail d'une opération montre le texte de la banque.

Si l'import a relié une ligne à la mauvaise saisie, ouvrez celle-ci, **Détacher de la banque**, puis
reliez la ligne à la bonne depuis **À traiter** : voir [Contrôler avec la banque](controler.md).

## Revenir en arrière

**Annuler cet import**, ou **Annuler** dans la liste des imports, retire tout le fichier : les opérations
ajoutées sont supprimées, les saisies reliées redeviennent comme avant. **Défaire**, juste après un
import, fait de même. Talent refuse si une de ces opérations a été modifiée depuis ou fait partie d'un
relevé validé, ou si un compte concerné est clôturé. On ne peut pas retirer une seule ligne. Un compte créé
par l'import reste.
