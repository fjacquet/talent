# ADR-017 : garde réseau, limite d'essais et sessions restent les nôtres

## Statut

Acceptée.

## Contexte

Nous préférons une bibliothèque spécialisée et entretenue à du code de sécurité écrit par nous. La règle
pour remplacer : entretenue, de licence compatible, réussit tous nos tests d'attaque sans en retirer un,
et le code diminue. Trois bibliothèques ont été lues en source le 28 décembre 2026.

## Décision

Aucun remplacement, aucune dépendance ajoutée.

- Accès au réseau interne : `doyensec/safeurl` 0.2.6 (Apache-2.0, entretenue). Elle accepte une adresse
  publique écrite au format IPv6 « mappé » (`::ffff:8.8.8.8`), que nous refusons ; elle ne vérifie ni le
  protocole ni les identifiants après une redirection ; elle ne borne pas la taille des réponses ; elle
  n'a pas les points d'entrée dont nos tests d'attaque ont besoin. Nous reprenons de sa liste l'adresse
  `168.63.129.16` d'Azure. Les logos et les cours partagent désormais la même garde.
- Limite d'essais : `go-chi/httprate` 0.16.1 (MIT) compte sans borne du nombre de clients, avec l'horloge
  du système. `golang.org/x/time/rate` ne compte que pour un client : la table, sa borne et son ménage
  resteraient à écrire, soit presque tout notre code.
- Sessions : `alexedwards/scs` 2.9.0 (MIT) ne sait pas lister ni retirer les sessions d'une personne, ni
  celles d'une clé. Avec les jetons hachés, son parcours de toutes les sessions suivi de leur
  destruction ne supprime rien (essayé) : le jeton est haché deux fois. Son magasin PostgreSQL demande sa
  propre table et l'horloge de la base.

## Conséquences

- Mal : les plages d'adresses réservées sont à notre charge. Les relire quand `safeurl` change sa liste.
- Bien : les tests d'attaque restent entiers, et la base ne garde que l'empreinte d'un jeton.
- À revoir si une de ces bibliothèques comble ces manques.

## Alternatives écartées

- Envelopper `safeurl` en gardant notre filtre d'adresses : elle n'accepte pas de filtre.
- Donner à `httprate` un compteur borné à nous : c'est écrire le compteur que nous avons déjà.
