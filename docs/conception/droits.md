# Droits et isolation

## Principe

Chaque droit est contrôlé deux fois : en Go, puis dans PostgreSQL ([ADR-003](../adr/ADR-003-vie-privee-deux-fois.md)). Les tests d'accès tournent aussi sans le contrôle de Go.

Ce qui vient d'un compte porte l'identifiant de ce compte. Une seule question suffit alors : quel est mon niveau sur ce compte ?

| Valeur | Niveau | Permet |
| ---: | --- | --- |
| — | Aucun | Rien, pas même de savoir que le compte existe, à une exception près (« Dernier titulaire ») |
| 1 | Solde | Nom, type, devise et solde actuel |
| 2 | Lecture | Opérations, historique, rapports |
| 3 | Édition | Saisie, import, contrôle avec la banque |
| 4 | Titulaire | Réglages, accès, clôture, déverrouillage |

Le niveau est lu à chaque demande, jamais gardé avec l'objet. Un droit retiré l'est aussitôt, historique compris.

## Par ressource

| Ressource | Voir | Modifier |
| --- | --- | --- |
| Compte : nom, type, devise | Solde | Titulaire |
| Compte : IBAN, note, ouverture | Lecture | Titulaire |
| Opération, lignes, lignes bancaires | Lecture | Édition |
| Relevé | Lecture | Édition ; déverrouiller : Titulaire |
| Accès au compte | Titulaire ; chacun voit son niveau | Titulaire |
| Aperçu d'import | Son auteur | Son auteur |
| Catégories, [noms connus](../adr/ADR-035-noms-appris.md), projets, alias | Tout membre | Tout membre |
| Tiers | Propriétaire, ou tout membre une fois commun | Idem |
| Groupe, ordre, masquage, « compte dans le total » | Soi-même | Soi-même |
| Membres de la famille | Tout membre | Administrateur ; chacun peut partir |

Un administrateur n'a aucun droit particulier sur les comptes.

## Cas délicats

- **Interdit ou inexistant** : même réponse 404. Une règle violée à cause d'un objet caché donne un message général.
- **Virement vers un compte non visible** : la base répond seulement `complete` ou `awaiting`, et seulement à qui lit déjà un côté.
- **Import d'un compte hors de portée** : traité comme un compte inconnu. L'IBAN n'est donc pas unique dans la base, car un refus révélerait le compte.
- **Tiers** : privé à sa création, il devient commun dès qu'il sert sur un compte lu par une autre personne. C'est définitif.
- **Fusion** : elle agit aussi sur des comptes que l'auteur ne voit pas, et l'écran le dit toujours, que ce soit le cas ou non.
- **Solde seul** : qui note le solde chaque jour peut en déduire des mouvements. C'est inhérent à ce niveau.
- **IBAN** : à l'écran, seulement ses quatre derniers caractères. Il ne sort en entier que dans l'export d'une personne qui lit le compte.
- **Dernier titulaire, dernier administrateur** : la base refuse de les retirer. Qui est seul titulaire d'un compte ouvert ne peut ni quitter la famille ni en être retiré. **Exception à la règle du compte caché** : ce refus (`member_holds_accounts`) apprend à l'administrateur que la personne a un compte ouvert, sans dire lequel ni combien. Accepté : retirer la personne laisserait un compte ouvert sans titulaire.
- **Famille supprimée** : inaccessible aussitôt, effacée 30 jours plus tard.

## Dans PostgreSQL

### Rôles

| Rôle | Usage | Particularité |
| --- | --- | --- |
| `talent_owner` | Migrations | Propriétaire des tables, soumis aux règles (`FORCE`) |
| `talent_app` | Demandes des personnes | Ni propriétaire, ni `BYPASSRLS` |
| `talent_auth` | Connexion | Seul à lire clés, codes, sessions et invitations |
| `talent_policy` | Propriétaire des fonctions de contrôle | `BYPASSRLS`, sans connexion |
| `talent_backup` | Sauvegarde | `BYPASSRLS` |

`deploy/sql/roles.sql` les crée une fois, par un superutilisateur.

### Règle type

Chaque transaction fixe `app.user_id` et `app.space_id`. Les règles s'appuient sur une fonction :

```sql
CREATE FUNCTION talent.accounts_at(min smallint) RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT a.account_id
  FROM account_access a JOIN membership m USING (space_id, user_id)
  WHERE a.space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND a.user_id  = nullif(current_setting('app.user_id',  true), '')::uuid
    AND a.level >= min
$$;
```

La jointure avec `membership` coupe tout accès dès qu'une personne quitte la famille. Lire une opération demande `accounts_at(2)`, l'écrire `accounts_at(3)`.

### Ce que la base ne protège pas

Les règles par ligne rattrapent un filtre oublié ou faux dans le programme. Elles n'arrêtent pas qui exécuterait du SQL de son choix avec le rôle `talent_app` : il pourrait changer `app.user_id`. Cette protection est en Go, où les valeurs reçues sont des paramètres, jamais du texte ajouté à une requête.

Un superutilisateur de l'instance PostgreSQL ignore toutes ces règles.

## Tests

- `internal/httpapi/matrix_test.go` envoie chaque route au nom de chaque sorte de personne : les quatre niveaux, sans droit, administrateur, autre famille, ancien membre, anonyme.
- `internal/store/guard_test.go` refuse une table sans règle par ligne forcée, une vue sans `security_invoker`, et une fonction de contrôle mal protégée.
